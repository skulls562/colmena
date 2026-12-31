package loan

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/files"
	"github.com/skulls562/colmena/internal/task"
)

// Approval es un archivo aprobado: lleva la huella para que valga lo que se vio y no otra cosa.
type Approval struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
}

var errStale = conflict("loan.review_changed", "la lista cambió mientras la mirabas; revísala otra vez")

// Decide pone en su sitio lo aprobado y olvida lo demás: de eso se queda lo que hubiera aquí. Solo entonces se puede
// encender. Si se corta, se puede repetir.
func (s *Service) Decide(ctx context.Context, id string, approved []Approval) error {
	inst, err := s.Manager.Get(id)
	if err != nil {
		return err
	}
	free, err := s.Tasks.Keep(id, busyWhy)
	if err != nil {
		return err
	}
	defer free()
	release, err := hold(inst)
	if err != nil {
		return err
	}
	defer release()
	r := s.record(id)
	if r.State == StateArriving || r.State == StatePlacing || len(r.Review) == 0 {
		return errStale
	}
	var yes []Item
	for _, a := range approved {
		i := slices.IndexFunc(r.Review, func(i Item) bool { return i.Path == a.Path && i.SHA256 == a.SHA256 })
		if i < 0 {
			return errStale
		}
		yes = append(yes, r.Review[i])
	}
	root, err := os.OpenRoot(inst.Dir())
	if err != nil {
		return err
	}
	defer root.Close()
	for _, i := range yes {
		if err := s.approve(ctx, root, id, i); err != nil {
			return files.Explain(err)
		}
	}
	r.Review, r.Author = nil, ""
	if err := s.save(id, r); err != nil {
		return err
	}
	if err := os.RemoveAll(filepath.Join(s.work(id), heldDir)); err != nil {
		s.Log.Warn("borrar lo que no se aprobó", "instance", id, "error", err)
	}
	return nil
}

const partSuffix = ".colmena-nuevo"

func (s *Service) approve(ctx context.Context, root *os.Root, id string, i Item) error {
	if i.Change == ChangeRemoved {
		if err := root.Remove(i.Path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	in, err := os.Open(filepath.Join(s.work(id), heldDir, i.SHA256))
	if err != nil {
		return err
	}
	defer in.Close()
	if err := root.MkdirAll(path.Dir(i.Path), dirPerm); err != nil {
		return err
	}
	part := i.Path + partSuffix
	if err := root.Remove(part); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	out, err := root.OpenFile(part, os.O_CREATE|os.O_EXCL|os.O_WRONLY, filePerm)
	if err != nil {
		return err
	}
	defer root.Remove(part) //nolint:errcheck // tras renombrar ya no existe
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(out, h), reader{ctx, in})
	if err := errors.Join(err, out.Sync(), out.Close()); err != nil {
		return err
	}
	if hex.EncodeToString(h.Sum(nil)) != i.SHA256 {
		return fault.WithCode(fault.Conflict("«%s» cambió mientras esperaba; no se puso", i.Path), "loan.held_changed", map[string]string{"path": i.Path})
	}
	return root.Rename(part, i.Path)
}

// Recover vuelve a dejar encender aquí un servidor soltado. El que se prestó sigue desde donde estaba, y lo que devuelva
// después la otra persona entrará aparte; el que se devolvió se puede seguir usando.
func (s *Service) Recover(id, user string) (task.Task, error) {
	inst, err := s.Manager.Get(id)
	if err != nil {
		return task.Task{}, err
	}
	if r := s.record(id); r.State != StateOut && r.State != StateSent && r.State != StatePlacing {
		return task.Task{}, errNotLent
	}
	return s.Tasks.Start(task.Spec{Instance: id, Kind: RecoverKind, User: user,
		Run: func(ctx context.Context, p *task.Progress) error {
			release, err := hold(inst)
			if err != nil {
				return err
			}
			defer release()
			r := s.record(id)
			switch r.State {
			case StateSent:
				r.State = StateHere
				return s.save(id, r)
			case StatePlacing:
				p.StepCoded("Comparando los archivos", "sync.step.compare", nil, 0)
				now, err := look(ctx, inst, nil)
				if err != nil {
					return files.Explain(err)
				}
				if digest(now.locals()) == r.Target {
					return s.finish(ctx, inst, r, p) // la devolución ya estaba puesta
				}
				if r, err = s.revert(ctx, id, r); err != nil {
					return err
				}
			case StateOut:
			default:
				return errNotLent
			}
			return s.save(id, r.settled())
		},
		After: func(err error) { s.Audit(user, "loan.recover", id, "", err) }})
}
