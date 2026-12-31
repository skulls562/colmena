package app

import (
	"context"
	"log/slog"
	"path/filepath"

	"github.com/skulls562/colmena/internal/api"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/loan"
	"github.com/skulls562/colmena/internal/mc/server"
	"github.com/skulls562/colmena/internal/tandem"
)

// newLoans monta los préstamos a otras personas. Va delante de la sincronización: un servidor prestado o con programas sin
// revisar no se enciende, y lo demás lo decide ella.
func newLoans(ctx context.Context, c *core, log *slog.Logger, m *instance.Manager, j *jobs, sync *tandem.Service) (*loan.Service, error) {
	s, err := loan.New(ctx, loan.Options{
		Store: c.store, Manager: m, Backups: j.backups, Tasks: j.tasks, Sealer: c.auth, Log: log,
		Dir: filepath.Join(c.dir, "loans"), Next: sync, Synced: func(id string) bool { return sync.Status(id, false).On },
		Pinned: func(i *instance.Instance) map[string]any {
			if !isMinecraft(i) {
				return nil
			}
			return server.Pinned(i.Dir())
		},
		Audit: func(user, action, target, detail string, err error) {
			api.Audit(c.store, log, "", user, action, target, detail, err)
		},
	})
	if err != nil {
		return nil, err
	}
	sync.Refuse = s.Busy
	m.SetKeeper(s)
	return s, nil
}
