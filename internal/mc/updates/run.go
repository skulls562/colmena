package updates

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/skulls562/colmena/internal/backup"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/mc/content"
	"github.com/skulls562/colmena/internal/mc/doctor"
	"github.com/skulls562/colmena/internal/mc/server"
	"github.com/skulls562/colmena/internal/task"
)

// RunOptions son las condiciones con que se hace un cambio.
type RunOptions struct {
	User string
	// AutoRevert vuelve sola a la copia si el servidor no arranca bien.
	AutoRevert bool
	// Accept son los identificadores de los riesgos que se aceptan.
	Accept []string
}

const reserved = "se está actualizando"

// Run hace un cambio en segundo plano y se queda con el plan. El Ref de la tarea es el id del cambio.
func (e *Engine) Run(ctx context.Context, inst *instance.Instance, plan *Plan, o RunOptions) (Update, task.Task, error) {
	u, t, err := e.begin(ctx, inst, e.Complete(inst, plan), o)
	if err != nil {
		plan.Finish()
	}
	return u, t, err
}

func (e *Engine) begin(ctx context.Context, inst *instance.Instance, plan *Plan, o RunOptions) (Update, task.Task, error) {
	none := func(err error) (Update, task.Task, error) { return Update{}, task.Task{}, err }
	var missing []Risk
	for _, r := range plan.Risks {
		switch {
		case r.Level == Blocked:
			return none(fault.Conflict("%s. %s", r.Title, r.Detail))
		case r.Level == Confirm && !slices.Contains(o.Accept, r.ID):
			missing = append(missing, r)
		}
	}
	switch {
	case len(plan.Changes) == 0:
		return none(fault.Conflict("no hay nada que cambiar: ya está al día"))
	case len(missing) > 0:
		return none(&NotAccepted{missing})
	}
	before, err := e.snapshot(inst)
	if err != nil {
		return none(err)
	}
	release, err := inst.Seize(reserved)
	if err != nil {
		return none(err)
	}
	u := Update{
		ID: task.NewID(), Kind: plan.Kind, Title: shorten(plan.Title), TitleCode: plan.TitleCode, TitleParams: plan.TitleParams,
		Status: Running, Phase: PhaseCopy, AutoRevert: o.AutoRevert, Changes: plan.Changes,
		Accepted: append([]string{}, o.Accept...), User: o.User, CreatedAt: now(), Before: before, instance: inst.ID(),
	}
	if err := e.save(ctx, u); err != nil {
		release()
		return none(err)
	}
	j := &job{e: e, inst: inst, u: u, plan: plan, release: release, known: e.knownIncidents(ctx, inst.ID())}
	t, err := e.Tasks.Start(task.Spec{Instance: inst.ID(), Kind: TaskKind, User: o.User, Ref: u.ID, Run: j.run, After: j.finish})
	if err != nil {
		release()
		u.Status, u.Phase, u.Error = Failed, PhaseEnd, fault.Text(err)
		return none(errors.Join(err, e.save(ctx, u)))
	}
	return u, t, nil
}

// snapshot anota cómo está el servidor, para poder dejarlo igual.
func (e *Engine) snapshot(inst *instance.Instance) (Before, error) {
	have, err := server.Installation(inst.Dir())
	if err != nil {
		return Before{}, fault.Conflict("%v", err)
	}
	vars := inst.View().Variables
	return Before{
		Variables: map[string]any{"mc_version": vars["mc_version"], "loader_version": vars["loader_version"]},
		Software:  have.Software, MCVersion: have.MCVersion, Build: have.Build, Online: inst.Online(),
	}, nil
}

// knownIncidents son los avisos que el servidor ya tenía: no cuentan como culpa del cambio. Los que
// aparecieron en un cambio que se deshizo sí cuentan, porque volverían a ser suyos.
func (e *Engine) knownIncidents(ctx context.Context, id string) map[string]bool {
	out := map[string]bool{}
	for _, i := range e.Incidents(id) {
		out[i.ID] = true
	}
	list, err := e.load(ctx, id)
	if err != nil {
		e.Log.Warn("leer el historial de actualizaciones", "instance", id, "error", err)
	}
	for _, u := range list {
		if u.Check != nil && !u.Check.OK {
			for _, i := range u.Check.Incidents {
				delete(out, i.ID)
			}
		}
	}
	return out
}

// job es un cambio en marcha. Solo lo toca la goroutine de su tarea.
type job struct {
	e    *Engine
	inst *instance.Instance
	u    Update
	plan *Plan // nil al deshacer
	// release suelta la instancia; nil si no está reservada, o si quedó bloqueada a propósito.
	release func()
	known   map[string]bool
	user    string // quien deshace
}

func (j *job) save(ctx context.Context) {
	if err := j.e.save(ctx, j.u); err != nil {
		j.e.Log.Error("guardar la ficha de una actualización", "instance", j.inst.ID(), "update", j.u.ID, "error", err)
	}
}

func (j *job) let() {
	if j.release != nil {
		j.release()
		j.release = nil
	}
}

// start enciende la instancia; si aún está reservada, suelta la reserva a la vez.
func (j *job) start() error {
	if j.release != nil {
		j.release = nil
		return j.inst.StartHeld()
	}
	_, err := j.e.Manager.Start(j.inst.ID())
	return err
}

// hold vuelve a reservar la instancia. Insiste un poco: alguien puede estar acabando de leer sus archivos.
func (j *job) hold(ctx context.Context) error {
	if j.release != nil {
		return nil
	}
	for deadline := time.Now().Add(holdWait); ; {
		release, err := j.inst.Seize(reserved)
		if err == nil {
			j.release = release
			return nil
		}
		if time.Now().After(deadline) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(holdPoll):
		}
	}
}

const (
	holdWait = 10 * time.Second
	holdPoll = 100 * time.Millisecond
	// watchPoll es cada cuánto se mira si sigue en marcha.
	watchPoll = 100 * time.Millisecond
)

func (j *job) run(ctx context.Context, p *task.Progress) error {
	e, id := j.e, j.inst.ID()
	// Se va a encender para comprobarlo: si se sincroniza con otros equipos, antes hay que tener el turno.
	if err := e.Manager.Claim(ctx, id); err != nil {
		return err
	}
	p.Step("Apagando el servidor", 0)
	if err := j.stop(ctx); err != nil {
		return err
	}
	copied, err := e.Backups.Take(ctx, j.inst, backup.Request{Name: "Antes de: " + shortTitle(j.u.Title), Reason: backup.ReasonPreUpdate, User: j.u.User}, p)
	if err != nil {
		j.u.ErrorCode = "update.copy_failed"
		return errors.Join(j.resume(), fmt.Errorf("copia previa: %w", asFault("no se cambió nada porque falló la copia previa", err)))
	}
	defer e.Backups.Hold(copied.ID)()
	j.u.BackupID, j.u.Phase, j.u.Changed = copied.ID, PhaseApply, true
	if err := e.save(ctx, j.u); err != nil { // sin esto, tras un corte no se sabría volver
		j.u.Changed = false
		return errors.Join(err, j.resume())
	}
	if err := j.apply(ctx, p); err != nil {
		return err
	}
	j.u.Phase = PhaseCheck
	j.save(ctx)
	check := j.check(ctx, p)
	j.u.Check = &check
	if check.OK {
		if !j.u.Before.Online {
			p.Step("Apagando, como estaba", 0)
			if err := j.stop(ctx); err != nil {
				e.Log.Warn("apagar tras comprobar una actualización", "instance", id, "error", err)
			}
		}
		j.u.Status = Done
		p.Message(j.u.Title + ": hecho y comprobado.")
		return nil
	}
	return j.failed(ctx, p, check)
}

// apply hace el cambio. Si se queda a medias, vuelve siempre a la copia.
func (j *job) apply(ctx context.Context, p *task.Progress) error {
	limited, cancel := context.WithTimeout(ctx, applyTimeout)
	defer cancel()
	changes, err := j.plan.Apply(limited, &Work{Inst: j.inst, Place: content.Place{Dir: j.inst.Dir(), User: j.u.User}, Progress: p, engine: j.e})
	if err == nil {
		j.u.Changes = changes
		return nil
	}
	if ctx.Err() != nil {
		err = fault.Conflict("se canceló")
	}
	if !j.plan.Partial {
		j.u.Changed = false
		j.u.ErrorCode = "update.apply_failed"
		return errors.Join(asFault("no se cambió nada", err), j.resume())
	}
	return j.back(ctx, p, asFault("no se pudo hacer el cambio", err))
}

// failed decide qué se hace con un cambio que no arrancó bien.
func (j *job) failed(ctx context.Context, p *task.Progress, check Check) error {
	why := fault.Conflict("el servidor no arrancó bien después del cambio: %s", check.reason())
	if j.u.AutoRevert {
		return j.back(ctx, p, why)
	}
	j.u.ErrorCode = "update.check_failed"
	// Se deja apagado: encendido podría seguir estropeando el mundo.
	if err := j.stop(context.WithoutCancel(ctx)); err != nil {
		j.e.Log.Warn("apagar un servidor que no arrancó bien", "instance", j.inst.ID(), "error", err)
	}
	p.Message("Se dejó apagado. Puedes volver a la copia de antes con un clic.")
	return why
}

// back vuelve a la copia porque algo falló, y lo deja como estaba. No se corta aunque se cancele la tarea.
func (j *job) back(ctx context.Context, p *task.Progress, why error) error {
	ctx = context.WithoutCancel(ctx)
	if err := j.restore(ctx, p, systemUser); err != nil {
		j.u.ErrorCode = "update.revert_failed"
		return errors.Join(fault.Conflict("%s. Además, no se pudo volver a la copia: %s", fault.Text(why), fault.Text(err)), err)
	}
	check := newCheck()
	check.OK = true
	if j.u.Before.Online {
		check = j.check(ctx, p)
	} else {
		j.let()
	}
	j.u.RevertCheck = &check
	j.u.ErrorCode = "update.auto_reverted"
	p.Message("Se volvió a la copia de antes: el servidor está como estaba.")
	return fault.Conflict("%s. Se volvió a la copia de antes", fault.Text(why))
}

// restore devuelve la instancia a la copia previa y la suelta.
func (j *job) restore(ctx context.Context, p *task.Progress, user string) error {
	before := j.u.Status
	if before == Running {
		before = Failed
	}
	j.u.Status, j.u.Phase = Reverting, PhaseRevert
	j.save(ctx)
	if err := j.hold(ctx); err != nil {
		j.u.Status = before
		return err
	}
	blocked, err := j.e.Backups.RestoreHeld(ctx, j.inst, j.u.BackupID, user, p)
	if blocked {
		j.release = nil // sigue bloqueada hasta que se reinicie Colmena
	}
	if err != nil {
		j.u.Status = before
		return err
	}
	_, err = j.e.Manager.Update(ctx, j.inst.ID(), instance.Input{Variables: j.u.Before.Variables})
	if err == nil {
		err = content.ForgetSince(j.inst.Dir(), j.u.CreatedAt)
	}
	if err != nil {
		j.u.Status = Failed
		return err
	}
	j.inst.SetInstalled("")
	at := now()
	j.u.Status, j.u.RevertedAt, j.u.RevertedBy = Reverted, &at, user
	return nil
}

// stop apaga el servidor y espera.
func (j *job) stop(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, stopTimeout)
	defer cancel()
	err := j.inst.Drain(ctx)
	if errors.Is(err, context.DeadlineExceeded) {
		return fault.Conflict("el servidor no terminó de apagarse")
	}
	return err
}

// resume vuelve a encender lo que estaba encendido cuando no se llegó a cambiar nada.
func (j *job) resume() error {
	if !j.u.Before.Online {
		return nil
	}
	return j.start()
}

// check enciende el servidor y mira si llega a «listo» y sigue bien un rato después.
func (j *job) check(ctx context.Context, p *task.Progress) Check {
	p.Step("Encendiendo para comprobar", 0)
	out := newCheck()
	began := now()
	if err := j.start(); err != nil {
		out.Error = fault.Text(err)
		return out
	}
	waiting, cancel := context.WithTimeout(ctx, j.e.Ready)
	defer cancel()
	err := j.inst.AwaitReady(waiting)
	out.Ready, out.Seconds = err == nil, int(time.Since(began)/time.Second)
	switch {
	case ctx.Err() != nil:
		out.Error, out.ErrorCode = "se canceló la comprobación", "check.canceled"
		return out
	case errors.Is(err, context.DeadlineExceeded):
		mins := int(j.e.Ready / time.Minute)
		out.Error = fmt.Sprintf("en %d minutos no terminó de arrancar", mins)
		out.ErrorCode, out.ErrorParams = "check.timeout", map[string]string{"minutes": strconv.Itoa(mins)}
	case err != nil:
		out.Error, out.ErrorCode = "se cerró antes de terminar de arrancar", "check.exited"
		if last := j.inst.View().LastError; last != "" {
			short := shorten(last)
			out.Error += ": " + short
			out.ErrorParams = map[string]string{"last": short}
		}
	}
	p.Step("Comprobando que todo va bien", 0)
	if stopped := j.watch(ctx, out.Ready); stopped && out.Error == "" {
		out.Error, out.ErrorCode, out.ErrorParams = "arrancó, pero se cerró enseguida", "check.crashed_after_start", nil
	}
	if ctx.Err() != nil {
		out.Error, out.ErrorCode, out.ErrorParams = "se canceló la comprobación", "check.canceled", nil
	}
	for _, i := range j.e.Incidents(j.inst.ID()) {
		if grave(i) && !j.known[i.ID] && !i.LastAt.Before(began) && len(out.Incidents) < maxItems {
			out.Incidents = append(out.Incidents, Incident{ID: i.ID, Rule: i.Rule, Title: i.Title, Detail: i.Detail, Hint: i.Hint, Params: i.Params})
		}
	}
	if out.OK = out.Error == "" && len(out.Incidents) == 0; !out.OK {
		out.Findings = j.findings(ctx)
	}
	return out
}

func newCheck() Check { return Check{Incidents: []Incident{}, Findings: []content.Finding{}} }

// findings revisa los plugins y mods sin usar la red.
func (j *job) findings(ctx context.Context) []content.Finding {
	out := []content.Finding{}
	list, err := j.e.Content.Audit(ctx, j.inst.Dir())
	if err != nil {
		return out // vanilla no tiene, o la carpeta no se deja leer: el aviso principal ya está
	}
	for _, f := range list {
		if f.Severity == content.Bad && len(out) < maxItems {
			out = append(out, f)
		}
	}
	return out
}

// watch espera a que pase el tiempo de observación, también tras una caída: el doctor tarda un poco en leer
// los informes de fallo. Dice si el servidor dejó de estar en marcha.
func (j *job) watch(ctx context.Context, ready bool) (stopped bool) {
	timer := time.NewTimer(j.e.Settle)
	defer timer.Stop()
	tick := time.NewTicker(watchPoll)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return stopped
		case <-timer.C:
			return stopped
		case <-tick.C:
			stopped = stopped || ready && j.inst.View().State != instance.StateRunning
		}
	}
}

// grave decide qué avisos del doctor hacen que un cambio no valga. Un plugin que no se activa solo es una
// advertencia para el doctor, pero si antes del cambio iba, el cambio lo rompió.
func grave(i doctor.Incident) bool { return i.Severity == doctor.Bad || i.Rule == "plugin" }

func (c Check) reason() string {
	var out []string
	if c.Error != "" {
		out = append(out, c.Error)
	}
	for _, i := range c.Incidents[:min(len(c.Incidents), 3)] {
		out = append(out, i.Title)
	}
	for _, f := range c.Findings[:min(len(c.Findings), 3)] {
		out = append(out, f.Title)
	}
	return strings.Join(out, "; ")
}

// finish anota el final, también si la tarea no llegó a empezar o entró en pánico.
func (j *job) finish(err error) {
	at := now()
	j.u.Phase = PhaseEnd
	if j.plan != nil {
		j.plan.Finish()
		j.u.FinishedAt = &at
	}
	if err != nil {
		j.u.Error = shortenTo(fault.Text(err), 4*maxDetail)
		if errors.Is(err, context.Canceled) {
			j.u.Error, j.u.ErrorCode = "se canceló", "update.canceled"
		}
		if j.u.Status == Running || j.u.Status == Reverting {
			j.u.Status = Failed
		}
	}
	j.save(context.Background())
	j.let()
	who, action := j.u.User, TaskKind
	if j.plan == nil {
		who, action = j.user, RevertTask
	}
	detail := j.u.Title
	if err != nil {
		detail += ": " + j.u.Error
	}
	j.e.Audit(who, action, j.inst.ID(), shorten(detail), err)
	j.e.forgetOld(context.Background(), j.inst.ID())
}

// Revert vuelve en segundo plano a la copia de antes de un cambio, enciende el servidor para comprobarlo y lo
// deja encendido o apagado, como estaba antes del cambio.
func (e *Engine) Revert(ctx context.Context, inst *instance.Instance, id, user string) (task.Task, error) {
	u, err := e.Get(ctx, inst.ID(), id)
	if err != nil {
		return task.Task{}, err
	}
	if !u.Revertible {
		return task.Task{}, fault.Conflict("no se puede deshacer. %s", u.RevertNote)
	}
	release, err := inst.Seize("se está volviendo a la copia de antes de actualizar")
	if err != nil {
		return task.Task{}, err
	}
	// Volver a leer ya con la instancia reservada evita una doble reversión en carrera.
	u, err = e.Get(ctx, inst.ID(), id)
	if err != nil {
		release()
		return task.Task{}, err
	}
	if !u.Revertible {
		release()
		return task.Task{}, fault.Conflict("no se puede deshacer. %s", u.RevertNote)
	}
	u.instance = inst.ID()
	j := &job{e: e, inst: inst, u: u, release: release, user: user, known: e.knownIncidents(ctx, inst.ID())}
	t, err := e.Tasks.Start(task.Spec{Instance: inst.ID(), Kind: RevertTask, User: user, Ref: id, Run: j.revert, After: j.finish})
	if err != nil {
		release()
	}
	return t, err
}

func (j *job) revert(ctx context.Context, p *task.Progress) error {
	defer j.e.Backups.Hold(j.u.BackupID)()
	if err := j.e.Manager.Claim(ctx, j.inst.ID()); err != nil {
		return err
	}
	online := j.inst.Online()
	stay := j.u.Before.Online || online
	if err := j.restore(ctx, p, j.user); err != nil {
		if online && j.release != nil { // no se tocó nada: que siga como estaba
			if serr := j.start(); serr != nil && !fault.Is(serr, fault.KindConflict) {
				err = errors.Join(err, serr)
			}
		}
		return err
	}
	j.u.Error, j.u.ErrorCode, j.u.ErrorParams = "", "", nil
	check := j.check(ctx, p)
	j.u.RevertCheck = &check
	if !stay {
		if err := j.stop(ctx); err != nil {
			j.e.Log.Warn("apagar tras deshacer una actualización", "instance", j.inst.ID(), "error", err)
		}
	}
	if !check.OK {
		j.u.ErrorCode = "update.revert_check_failed"
		return fault.Conflict("se volvió a la copia de antes, pero el servidor no arranca bien: %s", check.reason())
	}
	p.Message("El servidor está como antes del cambio, y arranca bien.")
	return nil
}

const interrupted = "Colmena se cerró a mitad de una actualización; vuelve a la copia de antes desde Actualizaciones"

// Recover ordena los cambios que un corte dejó a medias. Se llama antes de encender nada y de reanudar
// instalaciones; resume, que puede ser nil, hay que llamarla después.
func (e *Engine) Recover(ctx context.Context) (resume func()) {
	list, err := e.load(ctx, "")
	if err != nil {
		e.Log.Error("leer las actualizaciones a medias", "error", err)
		return nil
	}
	var again []Update
	for _, u := range list {
		if u.Status != Running && u.Status != Reverting {
			continue
		}
		inst, err := e.Manager.Get(u.instance)
		if err != nil {
			continue
		}
		at := now()
		cut := u.Phase
		u.Error, u.ErrorCode, u.FinishedAt = "Colmena se cerró antes de terminar", "update.interrupted", &at
		if cut == PhaseApply || cut == PhaseRevert {
			inst.SetInstalled(interrupted) // ni se enciende ni se instala encima de algo a medias
			if u.AutoRevert || cut == PhaseRevert {
				again = append(again, u)
			}
		}
		u.Status, u.Phase = Failed, PhaseEnd
		if err := e.save(ctx, u); err != nil {
			e.Log.Error("guardar la ficha de una actualización", "update", u.ID, "error", err)
		}
	}
	if len(again) == 0 {
		return nil
	}
	return func() {
		for _, u := range again {
			inst, err := e.Manager.Get(u.instance)
			if err == nil {
				_, err = e.Revert(ctx, inst, u.ID, systemUser)
			}
			if err != nil {
				e.Log.Error("volver a la copia tras un corte", "instance", u.instance, "error", err)
			}
		}
	}
}

// asFault conserva un error que se puede enseñar y le pone delante qué pasó.
func asFault(what string, err error) error {
	if f, ok := fault.As(err); ok {
		return &fault.Error{Kind: f.Kind, Field: f.Field, Message: what + ": " + f.Message}
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return fault.Conflict("%s: se canceló o tardó demasiado", what)
	}
	return fmt.Errorf("%s: %w", what, err)
}

func shorten(s string) string { return shortenTo(s, maxDetail) }

func shortenTo(s string, limit int) string {
	if r := []rune(s); len(r) > limit {
		return string(r[:limit-1]) + "…"
	}
	return s
}

// shortTitle deja sitio para «Antes de: » en el nombre de la copia.
func shortTitle(s string) string { return shortenTo(s, 45) }
