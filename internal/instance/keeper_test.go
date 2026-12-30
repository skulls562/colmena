package instance

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/template"
)

// turns es un Keeper que cuenta lo que se le pide.
type turns struct {
	mu    sync.Mutex
	holds bool
	asked int
	fail  error
}

func (k *turns) Holds(string) bool { k.mu.Lock(); defer k.mu.Unlock(); return k.holds }
func (k *turns) Ask(string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.asked++
	return k.fail
}
func (k *turns) Take(context.Context, string) error { return k.fail }
func (k *turns) give(v bool)                        { k.mu.Lock(); k.holds = v; k.mu.Unlock() }
func (k *turns) count() int                         { k.mu.Lock(); defer k.mu.Unlock(); return k.asked }

// Ningún camino enciende un servidor sincronizado sin el turno: todos se lo piden a quien lo reparte.
func TestEveryStartAsksForTheTurn(t *testing.T) {
	f := setup(t)
	f.opts.Installer.Register(template.MinecraftServer, &fakeMinecraft{exe: f.opts.Exe})
	f.opts.Doors = (&doorman{}).do
	var waker Waker
	f.opts.Sleepers = func(_ Door, w Waker) (func(), error) { waker = w; return func() {}, nil }
	k := &turns{}
	f.SetKeeper(k)
	id := f.minecraft()
	i, _ := f.Get(id)
	stopped := func(what string, want int) {
		t.Helper()
		if v := i.View(); v.State != StateStopped || i.Online() || k.count() != want {
			t.Errorf("%s: %s con %d peticiones; quería %d", what, v.State, k.count(), want)
		}
	}
	_, err := f.Start(id)
	if err != nil {
		t.Error(err)
	}
	stopped("encender", 1)
	if _, err := f.Restart(id); err != nil {
		t.Error(err)
	}
	stopped("reiniciar", 2)
	release, err := i.Seize("prueba")
	if err != nil {
		t.Fatal(err)
	}
	if err := i.StartHeld(); err != nil {
		t.Error(err)
	}
	release()
	stopped("encender reservada", 3)
	if _, err := f.Sleep(id, true); err != nil {
		t.Fatal(err)
	}
	waker.Wake()
	stopped("encender al entrar", 4)
	i.mu.Lock()
	i.cfg.Autostart = true
	i.mu.Unlock()
	f.Boot()
	stopped("arranque automático", 5)
	i.mu.Lock()
	i.cfg.Restart = template.Restart{Enabled: true, MaxAttempts: 3}
	i.scheduleRetry()
	i.mu.Unlock()
	for deadline := time.Now().Add(patience); k.count() < 6 && time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
	}
	stopped("reintento", 6)

	k.fail = fault.Conflict("en otro equipo")
	if _, err := f.Start(id); !fault.Is(err, fault.KindConflict) {
		t.Errorf("si no se puede ni pedir, se dice: %v", err)
	}
	if err := f.Claim(ctx, id); err == nil {
		t.Error("Claim debe decir por qué no")
	}
	// Con el turno se enciende, y sin él ya encendida un reinicio tras caerse no lo vuelve a pedir.
	k.give(true)
	if _, err := f.Start(id); err != nil {
		t.Fatal(err)
	}
	current := func() *run { i.mu.Lock(); defer i.mu.Unlock(); return i.run }
	before, first := k.count(), current()
	k.give(false)
	if _, err := f.Restart(id); err != nil {
		t.Fatal(err)
	}
	f.until(id, "reiniciada", func(View) bool { r := current(); return r != nil && r != first })
	if k.count() != before {
		t.Error("reiniciar encendida no suelta el turno")
	}
}

func TestWaitingForTheTurn(t *testing.T) {
	f := setup(t)
	k := &turns{}
	f.SetKeeper(k)
	id := f.create(Input{})
	i, _ := f.Get(id)
	f.must(f.Start(id))
	short, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
	defer cancel()
	if err := i.AwaitReady(short); err != context.DeadlineExceeded {
		t.Errorf("mientras se pide el turno, se espera: %v", err)
	}
	no := fault.Conflict("en otro equipo")
	i.Refuse(no)
	if err := i.AwaitReady(ctx); err != no {
		t.Errorf("%v", err)
	}
	k.give(true)
	f.must(f.Start(id))
	if err := i.AwaitReady(ctx); err != nil {
		t.Error(err)
	}
	if i.Quiet() {
		t.Error("está encendida")
	}
}

func TestTravelCarriesSecretsButNotTheMachine(t *testing.T) {
	f := setup(t)
	id := f.create(Input{Name: ptr("Mundo"), Tags: &[]string{"casa"}, Autostart: ptr(true), Variables: map[string]any{"token": "secreto", "max_players": 7}, Ports: map[string]int{"game": 27700}})
	i, _ := f.Get(id)
	tr := i.Travel()
	if tr.Secrets["token"] != "secreto" || tr.Variables["token"] != nil || tr.Variables["max_players"] != 7 || tr.Name != "Mundo" {
		t.Fatalf("%+v", tr)
	}
	created, release, err := f.Settle(ctx, "", tr)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if v := created.View(); v.Autostart || v.Restart.Enabled || v.Ports[0].Port == 27700 || created.Travel().Secrets["token"] != "secreto" || v.Tags[0] != "casa" {
		t.Errorf("%+v", v)
	}
	tr.Name, tr.Secrets, tr.Variables = "Otro", map[string]string{"token": "nuevo"}, map[string]any{"max_players": 9, "inventada": 1}
	if err := f.Adopt(ctx, id, tr); err != nil {
		t.Fatal(err)
	}
	if v := i.View(); v.Name != "Otro" || v.Variables["max_players"] != 9 || i.Travel().Secrets["token"] != "nuevo" || v.Ports[0].Port != 27700 || !v.Autostart {
		t.Errorf("%+v", v)
	}
	tr.Template = "broken"
	if err := f.Adopt(ctx, id, tr); err == nil {
		t.Error("otra plantilla no se pone encima")
	}
}
