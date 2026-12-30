package backup

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/skulls562/colmena/internal/archive"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/files"
	"github.com/skulls562/colmena/internal/glob"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/task"
)

// La restauración trabaja dentro de la carpeta interna de la instancia:
//
//	restore/new     lo que sale de la copia, ya comprobado
//	restore/old     lo que había
//	restore/commit  existe desde que todo lo viejo está apartado
//
// Sin commit, un corte se arregla devolviendo old a su sitio; con commit, terminando de
// colocar new. Así la instancia nunca queda con una mezcla de las dos.
const (
	restoreDir = files.Private + "/restore"
	newDir     = restoreDir + "/new"
	oldDir     = restoreDir + "/old"
	commitFile = restoreDir + "/commit"

	dirPerm    = 0o750
	filePerm   = 0o640
	renameWait = 3 * time.Second
	maxCommit  = 64 << 20
)

// plan es lo que hay que conservar de lo viejo: lo que la copia dice que no incluyó.
type plan struct {
	Exclude []string `json:"exclude"`
	Skipped []string `json:"skipped"`
	User    string   `json:"user"`
}

// RestoreOptions controla una restauración.
type RestoreOptions struct {
	// StartAfter enciende la instancia al terminar.
	StartAfter bool
	User       string
}

// Restore reemplaza en segundo plano los archivos de la instancia por los de una copia. Antes
// de tocar nada comprueba la copia, apaga la instancia y hace otra copia de lo que hay.
func (s *Service) Restore(ctx context.Context, instanceID, id string, o RestoreOptions) (task.Task, error) {
	r, err := s.ready(ctx, instanceID, id)
	if err != nil {
		return task.Task{}, err
	}
	set, err := s.Settings(ctx, instanceID)
	if err != nil {
		return task.Task{}, err
	}
	inst, err := s.Manager.Get(instanceID)
	if err != nil {
		return task.Task{}, err
	}
	release, err := inst.Seize("se está restaurando una copia de seguridad")
	if err != nil {
		return task.Task{}, err
	}
	job := &restoration{s: s, inst: inst, set: set, from: r, user: o.User}
	t, err := s.Tasks.Start(task.Spec{Instance: instanceID, Kind: "backup_restore", User: o.User, Ref: id, Run: job.run,
		After: func(err error) {
			switch {
			case job.dirty:
				inst.Block(halfRestored) // se libera al reiniciar Colmena, que termina de ordenarla
			case o.StartAfter:
				if serr := inst.StartHeld(); serr != nil {
					s.Log.Warn("encender tras restaurar", "instance", instanceID, "error", serr)
				}
			default:
				release()
			}
			s.Audit(o.User, "backup.restore_end", instanceID, id, err)
		}})
	if err != nil {
		release()
	}
	return t, err
}

const halfRestored = "una restauración quedó a medias; cierra los programas que usen la carpeta de la instancia y reinicia Colmena para terminarla"

// leftovers es un fallo al borrar lo viejo cuando la restauración ya terminó: solo ocupa espacio.
type leftovers struct{ error }

func (l leftovers) Unwrap() error { return l.error }

func isLeftover(err error) bool {
	var l leftovers
	return errors.As(err, &l)
}

type restoration struct {
	s    *Service
	inst *instance.Instance
	set  Settings
	from record
	user string
	// reason y name son los de la copia de lo que había; vacíos, los de una restauración normal.
	reason Reason
	name   string
	// dirty indica que los archivos pueden haber quedado a medias: no se debe encender.
	dirty bool
}

func (j *restoration) run(ctx context.Context, p *task.Progress) error {
	folder, err := files.Open(j.inst.Dir())
	if err != nil {
		return err
	}
	defer folder.Close()
	root := folder.Root()
	// Un resto de una restauración anterior se ordena antes de empezar otra.
	if err := recoverRoot(root); err != nil {
		j.dirty = !isLeftover(err)
		return files.Explain(err)
	}
	manifest, err := j.stage(ctx, root, p)
	if err != nil {
		return files.Explain(errors.Join(err, root.RemoveAll(restoreDir)))
	}
	p.StepCoded("Apagando la instancia", "backup.step.stop_instance", nil, 0)
	if err := j.inst.Drain(ctx); err != nil {
		return files.Explain(errors.Join(err, root.RemoveAll(restoreDir)))
	}
	if err := j.safetyCopy(ctx, root, manifest.Exclude, p); err != nil {
		return files.Explain(errors.Join(err, root.RemoveAll(restoreDir)))
	}
	p.StepCoded("Colocando los archivos", "backup.step.place_files", nil, 0)
	j.dirty = true
	untouched, err := swap(root, plan{manifest.Exclude, manifest.Skipped, j.user})
	if isLeftover(err) {
		j.s.Log.Warn("quedan restos de una restauración", "instance", j.inst.ID(), "error", err)
		p.MessageCoded("Restaurada; los restos de lo anterior se borrarán al reiniciar Colmena", "backup.msg.restored_leftovers", nil)
		err = nil
	}
	j.dirty = err != nil && !untouched
	return files.Explain(err)
}

// stage extrae la copia aparte mientras comprueba cada huella. La instancia puede seguir
// encendida.
func (j *restoration) stage(ctx context.Context, root *os.Root, p *task.Progress) (Manifest, error) {
	if err := files.Room(j.inst.Dir(), j.from.ContentSize, files.MinFree); err != nil {
		return Manifest{}, err
	}
	obj, err := j.s.openChecked(ctx, j.from, p)
	if err != nil {
		return Manifest{}, err
	}
	defer obj.Close()
	if err := root.MkdirAll(newDir, dirPerm); err != nil {
		return Manifest{}, err
	}
	p.StepCoded("Extrayendo", "backup.step.extract", nil, j.from.Size)
	i := newInspector()
	limits := archive.Limits{Bytes: j.from.ContentSize + maxManifest, Trusted: true}
	if _, err := archive.Extract(ctx, root, newDir, j.from.Format, obj, j.from.Size, limits, ownName, p.Add, i.visit); err != nil {
		return Manifest{}, err
	}
	return i.check()
}

// safetyCopy guarda lo que hay antes de reemplazarlo. Solo deja fuera exclude, que es justo lo
// que la restauración conserva: con las exclusiones de ahora se perdería sin respaldo lo que se
// excluyó después de hacer la copia que se restaura.
func (j *restoration) safetyCopy(ctx context.Context, root *os.Root, exclude []string, p *task.Progress) error {
	names, err := topNames(root)
	if err != nil || len(names) == 0 {
		return err
	}
	s := j.s
	r := s.newRecord(j.inst, j.set, cmp.Or(j.name, "Antes de restaurar"), false, cmp.Or(j.reason, ReasonPreRestore), j.user)
	if err := s.save(ctx, r, true); err != nil {
		return err
	}
	if err := s.produce(ctx, j.inst, j.set, exclude, &r, p); err != nil {
		s.finish(&r, err)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fault.Conflict("no se restauró nada porque falló la copia previa: %s", fault.Text(files.Explain(err)))
	}
	s.prune(ctx, r.instance, j.set.Keep, r.ID, j.from.ID)
	return nil
}

func topNames(root *os.Root) ([]string, error) {
	names, err := readDir(root, ".")
	return slices.DeleteFunc(names, func(n string) bool { return strings.EqualFold(n, files.Private) }), err
}

func readDir(root *os.Root, name string) ([]string, error) {
	items, err := archive.ReadDir(root, name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	names := make([]string, 0, len(items))
	for _, item := range items {
		names = append(names, item.Name())
	}
	return names, err
}

// beforeMove se llama antes de cada cambio en el disco; las pruebas simulan ahí un apagón.
var beforeMove = func() {}

// rename insiste un poco: en Windows un antivirus puede tener un archivo abierto un instante.
func rename(root *os.Root, from, to string) error {
	beforeMove()
	for deadline := time.Now().Add(renameWait); ; time.Sleep(100 * time.Millisecond) {
		err := root.Rename(from, to)
		if err == nil || errors.Is(err, fs.ErrNotExist) || time.Now().After(deadline) {
			return err
		}
	}
}

// moveAll mueve los elementos de una carpeta a otra. Devuelve los que movió, aunque falle.
func moveAll(root *os.Root, names []string, from, to string) (moved []string, err error) {
	for _, n := range names {
		if err := rename(root, path.Join(from, n), path.Join(to, n)); err != nil {
			return moved, fmt.Errorf("mover %s: %w", n, err)
		}
		moved = append(moved, n)
	}
	return moved, nil
}

// swap cambia lo que hay por lo extraído. untouched indica que, pese al error, la instancia
// quedó como estaba.
func swap(root *os.Root, keep plan) (untouched bool, err error) {
	data, err := json.Marshal(keep)
	if err != nil {
		return true, err
	}
	names, err := topNames(root)
	if err != nil {
		return true, err
	}
	if err := root.MkdirAll(oldDir, dirPerm); err != nil {
		return true, err
	}
	if moved, err := moveAll(root, names, ".", oldDir); err != nil {
		_, back := moveAll(root, moved, oldDir, ".")
		if back == nil {
			back = root.RemoveAll(restoreDir)
			return true, errors.Join(err, back)
		}
		return false, errors.Join(err, back)
	}
	if err := writeCommit(root, data); err != nil {
		_, back := moveAll(root, names, oldDir, ".")
		return back == nil, errors.Join(err, back)
	}
	fresh, err := readDir(root, newDir)
	if err != nil {
		return false, err
	}
	if moved, err := moveAll(root, fresh, newDir, "."); err != nil {
		return undo(root, moved, names, err)
	}
	return false, finish(root, keep)
}

// undo deshace un cambio que falló con el commit ya escrito.
func undo(root *os.Root, placed, names []string, cause error) (bool, error) {
	if _, err := moveAll(root, placed, ".", newDir); err != nil {
		return false, errors.Join(cause, err)
	}
	if err := root.Remove(commitFile); err != nil {
		return false, errors.Join(cause, err)
	}
	if _, err := moveAll(root, names, oldDir, "."); err != nil {
		return false, errors.Join(cause, err)
	}
	return true, errors.Join(cause, root.RemoveAll(restoreDir))
}

func writeCommit(root *os.Root, data []byte) error {
	beforeMove()
	const part = commitFile + partSuffix
	f, err := root.OpenFile(part, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, filePerm)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err := errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	beforeMove()
	return root.Rename(part, commitFile)
}

// finish devuelve a su sitio lo que la copia no incluía y borra lo demás. Se puede repetir.
func finish(root *os.Root, keep plan) error {
	exclude, err := glob.Parse(keep.Exclude)
	if err != nil {
		return err
	}
	err = archive.Walk(context.Background(), root, oldDir, func(name string, info fs.FileInfo) error {
		rel := strings.TrimPrefix(strings.TrimPrefix(name, oldDir), "/")
		// Las copias tampoco incluyen enlaces ni nombres que no son UTF-8.
		missing := rel != "" && (exclude.Match(rel) || slices.Contains(keep.Skipped, rel) || !utf8.ValidString(rel) || (!info.IsDir() && !info.Mode().IsRegular()))
		if !missing {
			return nil
		}
		if err := putBack(root, name, rel, info, keep.User); err != nil {
			return err
		}
		if info.IsDir() {
			return fs.SkipDir
		}
		return nil
	})
	if _, gone := root.Lstat(oldDir); errors.Is(gone, fs.ErrNotExist) {
		err = nil // un corte anterior llegó a borrarlo: ya se había conservado todo
	}
	if err != nil {
		return fmt.Errorf("conservar los archivos excluidos: %w", err)
	}
	// El commit se borra el último: sin él, un corte aquí haría creer que lo viejo está a medio
	// apartar y lo devolvería encima de lo nuevo.
	for _, name := range []string{oldDir, newDir, restoreDir} {
		beforeMove()
		if err := root.RemoveAll(name); err != nil {
			return leftovers{err}
		}
	}
	return nil
}

// putBack coloca en rel algo que la copia no traía. Si ahí ya hay una carpeta, las mezcla; si
// choca con otra cosa, va a la papelera de la instancia: nada se pierde sin avisar.
func putBack(root *os.Root, name, rel string, info fs.FileInfo, user string) error {
	there, err := root.Lstat(rel)
	switch {
	case err == nil && there.IsDir() && info.IsDir():
		items, err := archive.ReadDir(root, name)
		if err != nil {
			return err
		}
		for _, item := range items {
			if err := putBack(root, path.Join(name, item.Name()), path.Join(rel, item.Name()), item, user); err != nil {
				return err
			}
		}
		return nil
	case err == nil || !parentReady(root, rel):
		beforeMove()
		_, err := files.Discard(root, name, strings.ToValidUTF8(rel, "_"), user)
		return err
	}
	return rename(root, name, rel)
}

// parentReady crea la carpeta que contendrá name. Falla si en ese camino hay un archivo.
func parentReady(root *os.Root, name string) bool {
	return root.MkdirAll(path.Dir(name), dirPerm) == nil
}

// recoverRestore termina o deshace una restauración cortada por un apagón.
func recoverRestore(dir string) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	return recoverRoot(root)
}

func recoverRoot(root *os.Root) error {
	if _, err := root.Lstat(restoreDir); errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	data, err := readCommit(root)
	if errors.Is(err, fs.ErrNotExist) {
		old, err := readDir(root, oldDir)
		if err != nil {
			return err
		}
		if _, err := moveAll(root, old, oldDir, "."); err != nil {
			return err
		}
		return root.RemoveAll(restoreDir)
	}
	if err != nil {
		return err
	}
	var keep plan
	if err := json.Unmarshal(data, &keep); err != nil {
		return err
	}
	fresh, err := readDir(root, newDir)
	if err != nil {
		return err
	}
	if _, err := moveAll(root, fresh, newDir, "."); err != nil {
		return err
	}
	return finish(root, keep)
}

// readCommit lee la marca. El juego puede escribir en su carpeta: que no sea una tubería ni un
// archivo sin fin.
func readCommit(root *os.Root) ([]byte, error) {
	f, _, err := archive.OpenRegular(root, commitFile)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, maxCommit))
}
