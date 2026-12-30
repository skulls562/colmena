package schedule

import (
	"context"
	"time"

	"github.com/skulls562/colmena/internal/backup"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/mc/restart"
)

// lifecycleTimeout es lo máximo que se espera a que una instancia encienda o se apague.
const lifecycleTimeout = 15 * time.Minute

// Live son las acciones de verdad.
type Live struct {
	Manager *instance.Manager
	Backups *backup.Service
	Notifier
	// Restarts apaga y reinicia avisando; nil si no se puede.
	Restarts *restart.Service
}

// Instance implementa Actions.
func (l Live) Instance(id string) (Target, error) {
	i, err := l.Manager.Get(id)
	if err != nil {
		return Target{}, err
	}
	return Target{i.View().Name, i.Owner(), i.Template(), i.Location()}, nil
}

func (l Live) with(ctx context.Context, id string, do func(context.Context, *instance.Instance) error) error {
	i, err := l.Manager.Get(id)
	if err != nil {
		return err
	}
	limited, cancel := context.WithTimeout(ctx, lifecycleTimeout)
	defer cancel()
	err = do(limited, i)
	if limited.Err() != nil && ctx.Err() == nil {
		return fault.Conflict("la instancia tardó demasiado")
	}
	return err
}

// Start enciende y espera a que el juego esté listo. Si ya estaba encendida no hace nada.
func (l Live) Start(ctx context.Context, id string) error {
	return l.with(ctx, id, func(ctx context.Context, i *instance.Instance) error {
		if !i.Online() {
			if _, err := l.Manager.Start(id); err != nil {
				return err
			}
		}
		return i.AwaitReady(ctx)
	})
}

// Stop apaga y espera. Si ya estaba apagada no hace nada.
func (l Live) Stop(ctx context.Context, id string) error {
	return l.with(ctx, id, func(ctx context.Context, i *instance.Instance) error { return i.Drain(ctx) })
}

// Restart apaga, espera y vuelve a encender. Si estaba apagada, la enciende.
func (l Live) Restart(ctx context.Context, id string) error {
	if err := l.Stop(ctx, id); err != nil {
		return err
	}
	return l.Start(ctx, id)
}

// Smart apaga o reinicia avisando a quien juega, y espera a que termine.
func (l Live) Smart(ctx context.Context, id, user string, o restart.Options) error {
	if l.Restarts == nil {
		return fault.Conflict("este Colmena no sabe reiniciar con aviso")
	}
	return l.Restarts.Do(ctx, id, user, o)
}

// Backup hace una copia y espera a que termine.
func (l Live) Backup(ctx context.Context, id, name string) error {
	t, err := l.Backups.Create(ctx, id, backup.Request{Name: name, Reason: backup.ReasonScheduled, User: systemUser})
	if err != nil {
		return err
	}
	return l.Backups.Tasks.Wait(ctx, id, t.ID)
}

// Command envía una línea a la consola.
func (l Live) Command(_ context.Context, id, line string) error { return l.Manager.Command(id, line) }

// Notify envía un aviso.
func (l Live) Notify(ctx context.Context, webhook string, n Notice) error {
	return l.Send(ctx, webhook, n)
}
