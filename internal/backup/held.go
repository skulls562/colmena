package backup

import (
	"context"
	"errors"
	"os"
	"sync"

	"github.com/skulls562/colmena/internal/archive"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/files"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/task"
)

// Lo de este archivo es para quien ya tiene una tarea en marcha y la instancia reservada: hace lo mismo que
// Create y Restore, pero dentro de esa tarea.

// Hold impide que una copia se borre, a mano o por la retención, hasta que se llame a la función.
func (s *Service) Hold(id string) (release func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.holds[id]++
	return sync.OnceFunc(func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.holds[id]--; s.holds[id] <= 0 {
			delete(s.holds, id)
		}
	})
}

func (s *Service) held(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.holds[id] > 0
}

// Take hace una copia entera en la tarea de quien llama y espera a que termine. Solo devuelve sin error una
// que está completa en el disco. No aplica lo que el usuario excluye de sus copias, solo lo que la plantilla
// dice que se regenera: de ella depende poder volver atrás.
func (s *Service) Take(ctx context.Context, inst *instance.Instance, req Request, p *task.Progress) (Backup, error) {
	name, err := cleanName(req.Name)
	if err != nil {
		return Backup{}, err
	}
	set, err := s.Settings(ctx, inst.ID())
	if err != nil {
		return Backup{}, err
	}
	r := s.newRecord(inst, set, name, req.Pinned, req.Reason, req.User)
	if err := s.save(ctx, r, true); err != nil {
		return Backup{}, err
	}
	defer s.Hold(r.ID)()
	err = s.produce(ctx, inst, set, inst.Template().Backup.Exclude, &r, p)
	s.finish(&r, err)
	s.Audit(req.User, "backup.create", inst.ID(), r.ID+" "+string(req.Reason), err)
	if err != nil {
		return Backup{}, err
	}
	s.prune(ctx, inst.ID(), set.Keep, r.ID)
	return r.Backup, nil
}

// RestoreHeld es Restore dentro de la tarea de quien llama, que tiene la instancia reservada. Si blocked es
// true los archivos quedaron a medias: la instancia ya está bloqueada y no hay que soltarla; se ordena al
// volver a abrir Colmena.
func (s *Service) RestoreHeld(ctx context.Context, inst *instance.Instance, id, user string, p *task.Progress) (blocked bool, err error) {
	return s.restoreHeld(ctx, &restoration{s: s, inst: inst, user: user}, id, p)
}

func (s *Service) restoreHeld(ctx context.Context, job *restoration, id string, p *task.Progress) (blocked bool, err error) {
	inst := job.inst
	r, err := s.ready(ctx, inst.ID(), id)
	if err != nil {
		return false, err
	}
	set, err := s.Settings(ctx, inst.ID())
	if err != nil {
		return false, err
	}
	defer s.Hold(id)()
	job.set, job.from = set, r
	err = job.run(ctx, p)
	if job.dirty {
		inst.Block(halfRestored)
	}
	s.Audit(job.user, "backup.restore_end", inst.ID(), id, err)
	return job.dirty, err
}

// Unpack extrae una copia terminada, comprobando cada huella, en la carpeta vacía de otra instancia. Si
// falla puede dejar archivos: quien llama la borra.
func (s *Service) Unpack(ctx context.Context, instanceID, id, dir string, p *task.Progress) error {
	r, err := s.ready(ctx, instanceID, id)
	if err != nil {
		return err
	}
	defer s.Hold(id)()
	if err := files.Room(dir, r.ContentSize, files.MinFree); err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	obj, err := s.openChecked(ctx, r, p)
	if err != nil {
		return files.Explain(err)
	}
	defer obj.Close()
	p.Step("Extrayendo", r.Size)
	i := newInspector()
	limits := archive.Limits{Bytes: r.ContentSize + maxManifest, Trusted: true}
	if _, err := archive.Extract(ctx, root, ".", r.Format, obj, r.Size, limits, ownName, p.Add, i.visit); err != nil {
		return files.Explain(err)
	}
	_, err = i.check()
	return err
}

// Forget borra todas las copias de una instancia que se va a borrar para siempre.
func (s *Service) Forget(ctx context.Context, instanceID string) error {
	records, err := s.records(ctx, instanceID)
	if err != nil {
		return err
	}
	for _, r := range records {
		if s.inUse(instanceID, r.ID) {
			return fault.Conflict("una de sus copias se está usando; espera a que termine la tarea")
		}
		err = errors.Join(err, s.remove(ctx, r))
	}
	return err
}
