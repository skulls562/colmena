package loan

import (
	"cmp"
	"context"
	"errors"
	"io"
	"maps"
	"os"
	"strings"
	"time"

	"github.com/skulls562/colmena/internal/files"
	"github.com/skulls562/colmena/internal/friend"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/task"
)

// Clases de tarea. El prefijo «backup» es el que pide ver las copias para ver la tarea.
const (
	LendKind    = "backup_loan_lend"
	ReturnKind  = "backup_loan_return"
	RecoverKind = "backup_loan_recover"
	ReceiveKind = "backup_loan_receive"
)

// maxOdd es cuántos nombres que no pudieron salir se recuerdan para enseñarlos.
const maxOdd = 20

const busyWhy = "se está preparando un préstamo; espera a que termine"

// hold reserva un servidor apagado.
func hold(inst *instance.Instance) (release func(), err error) {
	if release, err = inst.Seize(busyWhy); err != nil {
		return nil, err
	}
	if inst.Online() {
		release()
		return nil, errRunning
	}
	return release, nil
}

// handOver apunta cómo está la carpeta y deja de encender el servidor aquí. Solo después se puede descargar el archivo.
func (s *Service) handOver(kind, id, user, action string, next func(record) (record, error)) (task.Task, error) {
	inst, err := s.Manager.Get(id)
	if err != nil {
		return task.Task{}, err
	}
	if _, err := next(s.record(id)); err != nil {
		return task.Task{}, err
	}
	return s.Tasks.Start(task.Spec{Instance: id, Kind: kind, User: user,
		Run: func(ctx context.Context, p *task.Progress) error {
			release, err := hold(inst)
			if err != nil {
				return err
			}
			defer release()
			r, err := next(s.record(id))
			if err != nil {
				return err
			}
			p.StepCoded("Comprobando cada archivo", "backup.step.check_files", nil, 0)
			_, secrets := inst.ForStranger()
			t, err := look(ctx, inst, secrets)
			if err != nil {
				return files.Explain(err)
			}
			if len(t.Files) > maxFiles || len(t.Dirs) > maxFiles {
				return errTooMany
			}
			names := map[string]sentFile{}
			for name, f := range t.Files {
				names[name] = sentFile{f.Size, f.Sent}
				if f.cleared() {
					r.Cleared++
				}
			}
			r.LeftOut = t.Odd[:min(len(t.Odd), maxOdd)]
			if err := (letter{Kind: kindLoan, Loan: r.Loan, Server: instance.Portable{Template: "x"}, Dirs: t.Dirs, Files: names}).check(); err != nil {
				return conflict("loan.names", "hay archivos cuyos nombres solo cambian en las mayúsculas; en otro equipo se pisarían")
			}
			if err := s.writeBase(id, t); err != nil {
				return files.Explain(err)
			}
			before := s.record(id)
			if err := s.save(id, r); err != nil {
				return err
			}
			// Se mira después de apuntarlo: quien lo sincronice desde ahora ya ve que está prestado.
			if s.synced(id) {
				return errors.Join(errSynced, s.save(id, before))
			}
			return nil
		},
		After: func(err error) { s.Audit(user, action, id, "", err) }})
}

// Lend presta un servidor a un amigo: desde que termina la tarea no se enciende aquí y se puede descargar su archivo.
func (s *Service) Lend(ctx context.Context, id, friendTo, user string) (task.Task, error) {
	if !s.On() {
		return task.Task{}, ErrOff
	}
	inst, err := s.Manager.Get(id)
	if err != nil {
		return task.Task{}, err
	}
	known, err := s.known(ctx, inst.Owner())
	if err != nil {
		return task.Task{}, err
	}
	var to friend.Public
	name, found := "", false
	for p, n := range known {
		if p.ID() == friendTo {
			to, name, found = p, n, true
		}
	}
	if !found {
		return task.Task{}, errFriend
	}
	if inst.View().Install.Status != instance.InstallReady {
		return task.Task{}, conflict("loan.not_installed", "espera a que el servidor esté instalado")
	}
	return s.handOver(LendKind, id, user, "loan.lend", func(r record) (record, error) {
		switch err := r.refusal(); {
		case r.Role == RoleBorrowed:
			return record{}, errBorrowed
		case err != nil:
			return record{}, err
		case s.synced(id):
			return record{}, errSynced
		}
		return record{Role: RoleLent, State: StateOut, Loan: task.NewID() + task.NewID(), Friend: to.Code(), Name: name, At: s.Now().UTC().Truncate(time.Second)}, nil
	})
}

// Return devuelve un servidor prestado: desde que termina la tarea no se enciende aquí y se puede descargar su archivo.
func (s *Service) Return(id, user string) (task.Task, error) {
	return s.handOver(ReturnKind, id, user, "loan.return", func(r record) (record, error) {
		if r.Role != RoleBorrowed {
			return record{}, errNotLent
		}
		if err := r.refusal(); err != nil {
			return record{}, err
		}
		r.State, r.At, r.Cleared = StateSent, s.Now().UTC().Truncate(time.Second), 0
		return r, nil
	})
}

// Parcel es el archivo de un servidor soltado, que se escribe al descargarlo. Se puede repetir.
type Parcel struct {
	Name    string
	s       *Service
	inst    *instance.Instance
	rec     record
	release func()
}

// Parcel prepara la descarga.
func (s *Service) Parcel(id string) (*Parcel, error) {
	inst, err := s.Manager.Get(id)
	if err != nil {
		return nil, err
	}
	r := s.record(id)
	if r.State != StateOut && r.State != StateSent {
		return nil, errNotLent
	}
	release, err := hold(inst)
	if err != nil {
		return nil, err
	}
	clean := strings.Map(func(r rune) rune {
		if strings.ContainsRune(`<>:"/\|?*`, r) || r < ' ' {
			return '-'
		}
		return r
	}, inst.View().Name)
	return &Parcel{Name: clean + ".colmena-prestamo", s: s, inst: inst, rec: r, release: release}, nil
}

// Close suelta el servidor.
func (x *Parcel) Close() { x.release() }

// Write escribe el archivo cifrado para la otra persona y firmado por la dueña de este servidor.
func (x *Parcel) Write(ctx context.Context, w io.Writer) error {
	t, ok, err := x.s.readBase(x.inst.ID())
	if err != nil || !ok {
		return cmp.Or(err, errMoved)
	}
	me, err := x.s.identity(ctx, x.inst.Owner())
	if err != nil {
		return err
	}
	to, err := friend.ParseCode(x.rec.Friend)
	if err != nil {
		return err
	}
	server, secrets := x.inst.ForStranger()
	maps.Copy(server.Variables, x.s.pinned(x.inst))
	l := letter{Schema: letterSchema, Kind: kindLoan, Loan: x.rec.Loan, From: me.Public().Code(), To: to.Code(), At: x.s.Now().UTC().Truncate(time.Second),
		Name: x.inst.View().Name, Server: server, Dirs: t.Dirs, Files: map[string]sentFile{}, Cleared: x.rec.Cleared}
	if x.rec.Role == RoleBorrowed {
		l.Kind = kindReturn
	}
	for name, f := range t.Files {
		l.Files[name] = sentFile{f.Size, f.Sent}
	}
	root, err := os.OpenRoot(x.inst.Dir())
	if err != nil {
		return err
	}
	defer root.Close()
	return send(ctx, w, me, to, l, root, secrets)
}

func (s *Service) synced(id string) bool { return s.Synced != nil && s.Synced(id) }

func (s *Service) pinned(i *instance.Instance) map[string]any {
	if s.Pinned == nil {
		return nil
	}
	return s.Pinned(i)
}
