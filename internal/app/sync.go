package app

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/skulls562/colmena/internal/api"
	"github.com/skulls562/colmena/internal/cloud"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/mc/server"
	"github.com/skulls562/colmena/internal/tandem"
	"github.com/skulls562/colmena/internal/template"
)

// farewell es lo que tienen los jugadores para leer que el servidor sigue en otro equipo.
const farewell = 10 * time.Second

// farewellLines lo dicen en el chat del juego. Ahí no se sabe el idioma de cada jugador: va en los dos.
var farewellLines = []string{
	"Este servidor sigue en otro equipo. Aquí se apaga en unos segundos.",
	"This server continues on another computer. It will shut down here in a few seconds.",
}

// newSync monta la sincronización entre equipos y le da la última palabra sobre qué se enciende.
func newSync(ctx context.Context, c *core, log *slog.Logger, m *instance.Manager, j *jobs, copies *cloud.Service, mc *server.Module) (*tandem.Service, error) {
	host, _ := os.Hostname() // sin nombre se usa uno genérico
	s, err := tandem.New(ctx, tandem.Options{
		Store: c.store, Manager: m, Backups: j.backups, Tasks: j.tasks, Cloud: copies, Sealer: c.auth, Log: log,
		Dir: filepath.Join(c.dir, "sync"), Device: cmp.Or(host, "Colmena"),
		Audit: func(user, action, target, detail string, err error) {
			api.Audit(c.store, log, "", user, action, target, detail, err)
		},
		Ready: func(ctx context.Context, i *instance.Instance, step func(string)) error {
			if !isMinecraft(i) {
				return nil
			}
			reinstall, err := mc.Ready(ctx, i.Dir(), step)
			if err != nil || !reinstall {
				return err
			}
			return i.InstallHeld(ctx, step)
		},
		Detach: func(i *instance.Instance) error {
			if !isMinecraft(i) {
				return nil
			}
			if err := server.Detach(i.Dir(), true); !errors.Is(err, server.ErrNotInstalled) {
				return err
			}
			return nil
		},
		Farewell: func(ctx context.Context, id string) {
			i, err := m.Get(id)
			if err != nil || !isMinecraft(i) {
				return
			}
			for _, line := range farewellLines {
				if m.Command(id, "say "+line) != nil {
					return
				}
			}
			select {
			case <-ctx.Done():
			case <-time.After(farewell):
			}
		},
	})
	if err != nil {
		return nil, err
	}
	m.SetKeeper(s)
	return s, nil
}

func isMinecraft(i *instance.Instance) bool {
	step, ok := i.Template().Provider()
	return ok && step.Name == template.MinecraftServer
}
