package schedule

import (
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/backup"
	"github.com/skulls562/colmena/internal/console"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/store"
	"github.com/skulls562/colmena/internal/template"
)

// Un comando permitido llega de verdad al juego en marcha, por tiempo y por un suceso. La
// prueba es lo que hace el juego (escribe su partida, responde), no lo que dice el programador.
func TestLiveCommandsReachTheGame(t *testing.T) {
	l := setupLive(t, instance.Input{})
	l.start()
	hourly := l.add("Respaldo", Trigger{Type: TriggerInterval, EveryS: 3600},
		Step{Action: ActionCommand, Command: "save", Args: map[string]any{"text": "hecho por {schedule}"}})
	greet := l.add("Saludo", Trigger{Type: TriggerEvent, Event: instance.EventJoin},
		Step{Action: ActionCommand, Command: "say", Args: map[string]any{"text": "Hola {player}"}})

	l.clock.advance(time.Hour - time.Second)
	l.tick()
	if runs, err := l.Runs(ctx, hourly.ID); err != nil || len(runs) != 0 {
		t.Fatalf("se adelantó: %+v %v", runs, err)
	}
	l.clock.advance(time.Second)
	l.tick()
	if run := l.finished(hourly.ID, 1); run.Status != RunOK || run.Cause != TriggerInterval {
		t.Fatalf("%+v", run)
	}
	l.until("partida guardada", func() bool { return l.said("] Mundo guardado") == 1 })
	if got := l.world(); got != "hecho por Respaldo\n" {
		t.Errorf("partida %q", got)
	}

	must(t, l.manager.Command(l.id, "join Ana"))
	if run := l.finished(greet.ID, 1); run.Status != RunOK || run.Cause != string(instance.EventJoin) {
		t.Errorf("%+v", run)
	}
	l.until("saludo", func() bool { return l.said("<Servidor> Hola Ana") == 1 })
}

// Lo que la plantilla no permite no llega al juego: ni al crear la tarea, ni con una tarea
// que ya estaba guardada (una plantilla que cambió o una base de datos tocada a mano).
func TestLiveForbiddenCommandsNeverReachTheGame(t *testing.T) {
	l := setupLive(t, instance.Input{})
	l.start()
	hourly := Trigger{Type: TriggerInterval, EveryS: 3600}
	for what, c := range map[string]struct {
		step  Step
		field string
	}{
		"fuera de la lista":     {Step{Command: "crash"}, "steps.command"},
		"cierre a mano":         {Step{Command: "stop"}, "steps.command"},
		"enseña un secreto":     {Step{Command: "token"}, "steps.command"},
		"línea entera":          {Step{Command: "say hola"}, "steps.command"},
		"mayúsculas":            {Step{Command: "SAY", Args: map[string]any{"text": "x"}}, "steps.command"},
		"vacío":                 {Step{}, "steps.command"},
		"otra línea":            {Step{Command: "say", Args: map[string]any{"text": "hola\ncrash"}}, "steps.args.text"},
		"parámetro inventado":   {Step{Command: "say", Args: map[string]any{"text": "x", "extra": "y"}}, "steps.args.extra"},
		"parámetro obligatorio": {Step{Command: "say"}, "steps.args.text"},
		"fuera del patrón":      {Step{Command: "join", Args: map[string]any{"player": "Ana; stop"}}, "steps.args.player"},
	} {
		c.step.Action = ActionCommand
		_, err := l.Create(ctx, l.id, Input{Name: ptr("Mala"), Trigger: &hourly, Steps: &[]Step{c.step}})
		var fe *fault.Error
		if !fault.Is(err, fault.KindInvalid) || !errors.As(err, &fe) || fe.Field != c.field {
			t.Errorf("%s: %v (campo %+v); quería %s", what, err, fe, c.field)
		}
	}
	if list := l.List(l.id); len(list) != 0 {
		t.Fatalf("quedaron tareas: %+v", list)
	}

	s := l.add("Buena", hourly, Step{Action: ActionCommand, Command: "say", Args: map[string]any{"text": "x"}})
	doc, err := l.opts.Store.Doc(ctx, store.Schedules, s.ID)
	must(t, err)
	var saved stored
	must(t, json.Unmarshal(doc.Data, &saved))
	saved.Steps = []Step{{Action: ActionCommand, Command: "crash"}}
	must(t, l.opts.Store.UpdateDoc(ctx, store.Schedules, s.ID, toJSON(saved)))
	l.open()
	if got, err := l.Get(l.id, s.ID); err != nil || got.Enabled || got.Steps[0].Command != "crash" {
		t.Fatalf("debía quedar a la vista y desactivada: %+v %v", got, err)
	}
	l.clock.advance(2 * time.Hour)
	l.tick()
	if _, err := l.RunNow(l.id, s.ID, "admin"); err != nil { // a mano sí se puede intentar
		t.Fatal(err)
	}
	if run := l.finished(s.ID, 1); run.Status != RunFailed || run.Cause != CauseManual || !strings.Contains(run.Error, "no permite ese comando") {
		t.Errorf("%+v", run)
	}

	// Los comandos llegan en orden: si este llegó y es el único, no hubo otro.
	must(t, l.manager.Command(l.id, "say fin"))
	l.until("último comando", func() bool { return l.said("<Servidor> fin") == 1 })
	if sent := l.lines(string(console.LevelCommand)); !slices.Equal(sent, []string{"say fin"}) {
		t.Errorf("llegaron al juego: %q", sent)
	}
	if v := l.inst.View(); v.State != instance.StateRunning {
		t.Errorf("%+v", v)
	}
}

// El vigilante: alguien mata el proceso desde fuera, Colmena lo ve caído, avisa al programador y
// reintenta hasta el límite. Los reintentos solo saltan cuando la prueba lo dice.
func TestLiveWatchdogRetriesAndTriggersSchedules(t *testing.T) {
	const maxAttempts, delay = 2, 5
	l := setupLive(t, instance.Input{Restart: &template.Restart{Enabled: true, MaxAttempts: maxAttempts, DelayS: delay}})
	l.start()
	onCrash := l.add("Al caer", Trigger{Type: TriggerEvent, Event: instance.EventCrashed}, Step{Action: ActionBackup})
	onReady := l.add("Al volver", Trigger{Type: TriggerEvent, Event: instance.EventReady},
		Step{Action: ActionCommand, Command: "save", Args: map[string]any{"text": "de vuelta"}})

	for crash := 1; crash <= maxAttempts+1; crash++ {
		l.clock.advance(time.Hour) // pasa la pausa entre disparos
		pid := l.spy.pid.Load()
		p, err := os.FindProcess(int(pid))
		must(t, err)
		must(t, p.Kill())
		l.until("caída", func() bool { return l.inst.View().State == instance.StateCrashed })

		v := l.inst.View()
		if v.ExitCode == nil || *v.ExitCode == 0 || !strings.Contains(v.LastError, "se cerró de forma inesperada") || v.StartedAt != nil {
			t.Errorf("caída %d: %+v", crash, v)
		}
		if run := l.finished(onCrash.ID, crash); run.Status != RunOK || run.Cause != string(instance.EventCrashed) {
			t.Errorf("caída %d: %+v", crash, run)
		}
		if list, err := l.backups.List(ctx, l.id); err != nil || len(list) != crash || list[0].Status != backup.StatusReady || list[0].Hot {
			t.Errorf("caída %d: copias %+v %v", crash, list, err)
		}
		if crash > maxAttempts {
			break
		}

		// Sigue caída hasta que se cumple la espera, y entonces vuelve sola.
		if d := l.timers.delays(); !slices.Equal(d, []time.Duration{delay * time.Second}) || l.inst.Online() {
			t.Fatalf("caída %d: esperas %v", crash, d)
		}
		l.timers.fire()
		must(t, l.inst.AwaitReady(ctx))
		if l.spy.pid.Load() == pid || l.inst.View().LastError != "" {
			t.Errorf("caída %d: no es un proceso nuevo: %+v", crash, l.inst.View())
		}
		if run := l.finished(onReady.ID, crash); run.Status != RunOK {
			t.Errorf("caída %d: %+v", crash, run)
		}
		l.until("partida guardada", func() bool { return l.said("] Mundo guardado") == crash })
	}

	if d := l.timers.delays(); len(d) != 0 || l.inst.Online() || l.inst.View().State != instance.StateCrashed {
		t.Errorf("debía rendirse: esperas %v, %+v", d, l.inst.View())
	}
	log := strings.Join(l.lines(string(console.LevelSystem)), "\n")
	at := 0
	for _, want := range []string{"Reintento 1 de 2 en 5 s", "Reintento 2 de 2 en 5 s", "Se agotaron los 2 reintentos"} {
		n := strings.Index(log[at:], want)
		if n < 0 {
			t.Fatalf("falta %q en orden:\n%s", want, log)
		}
		at += n
	}
	l.start() // encender a mano vuelve a dar todos los reintentos
	must(t, l.manager.Command(l.id, "crash"))
	l.until("reintento nuevo", func() bool { return len(l.timers.delays()) == 1 })
	if l.said("Reintento 1 de 2 en 5 s") != 2 {
		t.Error(l.lines(string(console.LevelSystem)))
	}
}
