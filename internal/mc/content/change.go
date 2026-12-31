package content

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"time"

	"github.com/skulls562/colmena/internal/archive"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/files"
	"github.com/skulls562/colmena/internal/mc/server"
	"github.com/skulls562/colmena/internal/task"
)

const (
	privateDir = files.Private + "/content"
	historyDir = privateDir + "/history"
	changeFile = "change.json"
	// keepChanges es cuántos cambios se pueden deshacer, uno detrás de otro.
	keepChanges = 10
	maxChange   = 16 << 20
	// maxSkew es cuánto puede haberse atrasado el reloj desde un cambio.
	maxSkew  = 24 * time.Hour
	dirPerm  = 0o750
	filePerm = 0o640
)

// Clases de cambio.
const (
	ActionInstall = "install"
	ActionUpdate  = "update"
	ActionRemove  = "remove"
	ActionEnable  = "enable"
	ActionDisable = "disable"
	// ActionSet es poner un conjunto: puede instalar, cambiar, activar y quitar a la vez.
	ActionSet = "set"
)

// staged es un jar ya descargado y comprobado, a la espera de ir a su sitio.
type staged struct{ tmp, file string }

type moved struct {
	File   string `json:"file"`
	Stored string `json:"stored"`
	// SHA512 es la huella de lo que se guardó, que puede no ser la anotada: algunos plugins se actualizan solos.
	SHA512 string `json:"sha512,omitempty"`
}

// renamed es un jar que se activa o se desactiva: cambia de nombre sin moverse de la carpeta.
type renamed struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// change es un cambio hecho, con lo necesario para deshacerlo: qué se añadió y dónde se guardó lo
// que se quitó, y qué se activó o desactivó. Se escribe antes de tocar nada, así que también sirve si un corte lo deja a medias.
type change struct {
	Action string    `json:"action"`
	User   string    `json:"user"`
	At     time.Time `json:"at"`
	Names  []string  `json:"names"`
	Before []Entry   `json:"before"`
	Added  []string  `json:"added"`
	Moved  []moved   `json:"moved"`
	// Renamed van a nombres libres: ni los de otro jar ni los que deja libres este mismo cambio.
	Renamed []renamed `json:"renamed,omitempty"`
}

// turn apunta que e pasa a estar activado o desactivado.
func (c *change) turn(e Entry, on bool) {
	if to := turned(e.File, on); to != e.File {
		c.Renamed = append(c.Renamed, renamed{e.File, to})
	}
}

// disturbs indica si toca algo que el servidor puede tener abierto.
func (c change) disturbs() bool { return len(c.Moved) > 0 || len(c.Renamed) > 0 }

// Undo es lo que desharía Rollback.
type Undo struct {
	ID     string    `json:"id"`
	Action string    `json:"action"`
	Names  []string  `json:"names"`
	User   string    `json:"user"`
	At     time.Time `json:"at"`
}

var changePattern = regexp.MustCompile(`^\d{13}-[a-z0-9]{10}$`)

// apply cambia los jar y la lista anotada de una vez: si algo falla, deja todo como estaba.
func apply(root *os.Root, c change, after []Entry, add []staged) error {
	for _, s := range add {
		_, err := root.Lstat(s.file)
		if err == nil && !slices.ContainsFunc(c.Moved, func(m moved) bool { return fold(m.File) == fold(s.file) }) {
			return fault.Conflict("ya hay un archivo %s que no está anotado; muévelo o bórralo antes", s.file)
		}
	}
	for _, r := range c.Renamed {
		if _, err := root.Lstat(r.To); err == nil || slices.ContainsFunc(add, func(s staged) bool { return fold(s.file) == fold(r.To) }) {
			return fault.Conflict("ya hay un archivo %s; muévelo o bórralo antes", r.To)
		}
		if !validFile(r.To, path.Dir(r.From)) {
			return fault.Conflict("el nombre de %s es demasiado largo para desactivarlo", r.From)
		}
	}
	dir := path.Join(historyDir, nextID(root, c.At))
	if err := root.MkdirAll(dir, dirPerm); err != nil {
		return files.Explain(err)
	}
	// Lo que alguien ya borró a mano no se puede guardar ni devolver.
	c.Moved = slices.DeleteFunc(slices.Clone(c.Moved), func(m moved) bool { _, err := root.Lstat(m.File); return err != nil })
	for i, m := range c.Moved {
		sum, _ := hashFile(root, m.File) // sin huella se compara con la anotada
		c.Moved[i] = moved{File: m.File, Stored: path.Join(dir, strconv.Itoa(i)+jarSuffix), SHA512: sum.sha512}
	}
	for _, s := range add {
		c.Added = append(c.Added, s.file)
	}
	if err := c.write(root, dir); err != nil {
		return files.Explain(errors.Join(err, root.RemoveAll(dir)))
	}
	placed, err := swap(root, c, after, add)
	if err != nil {
		c.Added = placed // lo demás no es nuestro
		if back := revert(root, c); back != nil {
			// Lo que no volvió a su sitio solo está en dir: se queda, para poder deshacerlo cuando se arregle lo que estorba.
			return errors.Join(files.Explain(err), back, c.write(root, dir))
		}
		return errors.Join(files.Explain(err), root.RemoveAll(dir))
	}
	prune(root)
	return nil
}

// write guarda c en su carpeta de la historia, sin dejar a medias el que hubiera.
func (c change) write(root *os.Root, dir string) error {
	data, err := json.Marshal(c)
	if err != nil {
		return err
	}
	tmp := path.Join(dir, changeFile+".tmp")
	if err := root.WriteFile(tmp, data, filePerm); err != nil {
		return err
	}
	return root.Rename(tmp, path.Join(dir, changeFile))
}

// relocate mueve un jar a un sitio libre: Rename a secas pisaría lo que hubiera.
func relocate(root *os.Root, from, to string) error {
	if _, err := root.Lstat(to); err == nil {
		return fault.Conflict("ya hay un archivo %s; muévelo o bórralo antes", to)
	}
	return root.Rename(from, to)
}

// nextID nombra un cambio de forma que ordene después de los que ya hay.
func nextID(root *os.Root, at time.Time) string {
	ms := at.UnixMilli()
	if ids := history(root); len(ids) > 0 {
		last, _ := strconv.ParseInt(ids[0][:13], 10, 64) // changePattern ya vio que es un número
		ms = max(ms, last+1)
	}
	return fmt.Sprintf("%013d-%s", ms, task.NewID())
}

// swap hace el cambio y devuelve los jar que llegó a colocar.
func swap(root *os.Root, c change, after []Entry, add []staged) (placed []string, err error) {
	for _, m := range c.Moved {
		if err := root.Rename(m.File, m.Stored); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	}
	for _, r := range c.Renamed {
		if err := relocate(root, r.From, r.To); err != nil {
			return nil, err
		}
	}
	for _, s := range add {
		if err := root.MkdirAll(path.Dir(s.file), dirPerm); err != nil {
			return placed, err
		}
		if err := relocate(root, s.tmp, s.file); err != nil {
			return placed, err
		}
		placed = append(placed, s.file)
	}
	return placed, server.WriteSections(root, map[string]any{keyContent: after})
}

// revert devuelve los jar y la lista a como estaban antes de c. Se puede repetir.
func revert(root *os.Root, c change) error {
	there := func(name string) bool { _, err := root.Lstat(name); return err == nil }
	for _, r := range c.Renamed {
		if there(r.To) && there(r.From) {
			return fault.Conflict("hay otro archivo en %s; muévelo para poder deshacer el cambio", r.From)
		}
	}
	stored := map[string]bool{}
	for _, m := range c.Moved {
		if _, err := root.Lstat(m.Stored); err == nil {
			stored[fold(m.File)] = true
		}
	}
	for _, name := range c.Added {
		// Lo que se añadió encima de algo quitado solo se borra si lo quitado sigue guardado: si no,
		// ya se devolvió a su sitio.
		replaced := slices.ContainsFunc(c.Moved, func(m moved) bool { return fold(m.File) == fold(name) })
		if replaced && !stored[fold(name)] {
			continue
		}
		if err := root.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return files.Explain(err)
		}
	}
	for _, r := range c.Renamed {
		if !there(r.To) {
			continue // no se llegó a cambiar, o ya se devolvió
		}
		if err := root.Rename(r.To, r.From); err != nil {
			return files.Explain(err)
		}
	}
	for _, m := range c.Moved {
		if !stored[fold(m.File)] {
			continue
		}
		if _, err := root.Lstat(m.File); err == nil {
			return fault.Conflict("hay otro archivo en %s; muévelo para poder deshacer el cambio", m.File)
		}
		if err := root.Rename(m.Stored, m.File); err != nil {
			return files.Explain(err)
		}
	}
	return server.WriteSections(root, map[string]any{keyContent: c.Before})
}

// history devuelve los identificadores de los cambios guardados, el más nuevo primero. Los que
// dicen ser del futuro no los hizo Colmena, y taparían a los de verdad.
func history(root *os.Root) []string {
	items, err := archive.ReadDir(root, historyDir)
	if err != nil {
		return nil // no hay ninguno, o no se deja leer: no hay nada que deshacer
	}
	var ids []string
	limit := fmt.Sprintf("%013d", time.Now().Add(maxSkew).UnixMilli())
	for _, i := range items {
		if i.IsDir() && changePattern.MatchString(i.Name()) && i.Name()[:13] < limit {
			ids = append(ids, i.Name())
		}
	}
	slices.SortFunc(ids, func(a, b string) int { return cmp.Compare(b, a) })
	return ids
}

func prune(root *os.Root) {
	ids := history(root)
	for _, id := range ids[min(len(ids), keepChanges):] {
		_ = root.RemoveAll(path.Join(historyDir, id)) // si queda, se borra con el próximo cambio
	}
}

// lastChange lee el último cambio. El juego puede escribir en la carpeta: se comprueba todo.
func lastChange(root *os.Root, t Target) (id string, c change, ok bool) {
	for _, id := range history(root) {
		f, _, err := archive.OpenRegular(root, path.Join(historyDir, id, changeFile))
		if err != nil {
			continue
		}
		data, err := io.ReadAll(io.LimitReader(f, maxChange))
		f.Close()
		var c change
		if err != nil || json.Unmarshal(data, &c) != nil || !c.valid(id, t.Dir) {
			continue
		}
		return id, c, true
	}
	return "", change{}, false
}

func (c change) valid(id, dir string) bool {
	for _, name := range c.Added {
		if !jarIn(name, dir) {
			return false
		}
	}
	for i, m := range c.Moved {
		if !jarIn(m.File, dir) || m.Stored != path.Join(historyDir, id, strconv.Itoa(i)+jarSuffix) {
			return false
		}
	}
	for _, r := range c.Renamed {
		if !jarIn(r.From, dir) || !jarIn(r.To, dir) || r.To == r.From || r.To != turned(r.From, isOff(r.From)) {
			return false
		}
	}
	return !slices.ContainsFunc(c.Before, func(e Entry) bool { return !e.valid(dir) })
}

func undoOf(root *os.Root, t Target) *Undo {
	id, c, ok := lastChange(root, t)
	if !ok {
		return nil
	}
	names := []string{}
	for _, n := range c.Names[:min(len(c.Names), maxEntries)] {
		names = append(names, tidy(n))
	}
	return &Undo{ID: id, Action: tidy(c.Action), Names: names, User: tidy(c.User), At: c.At}
}
