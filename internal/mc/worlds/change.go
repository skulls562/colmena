package worlds

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/skulls562/colmena/internal/archive"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/files"
	"github.com/skulls562/colmena/internal/mc/content"
	"github.com/skulls562/colmena/internal/mc/props"
	"github.com/skulls562/colmena/internal/mc/server"
)

// Reset es lo que se quiere empezar de nuevo.
type Reset struct {
	// World es el nombre exacto del mundo.
	World string
	// Dimension borra solo esa parte; vacía, el mundo entero.
	Dimension string
	// Seed es la semilla del mundo nuevo: nil deja la elegida y vacía, una al azar.
	Seed *string
	// DropDatapacks quita también los paquetes de datos, que si no se conservan para el mundo nuevo.
	DropDatapacks bool
}

// Check mira si se puede hacer, sin tocar nada. Conviene llamarlo antes de una copia que puede tardar.
func (s *Service) Check(ctx context.Context, root *os.Root, wanted string, r Reset) error {
	w, err := s.Find(ctx, root, wanted, r.World)
	if err != nil {
		return err
	}
	if r.Seed != nil {
		if r.Dimension != "" {
			return fault.Invalid("seed", "la semilla solo se puede cambiar al empezar el mundo entero")
		}
		if err := s.checkSeed(root, wanted, *r.Seed); err != nil {
			return err
		}
	}
	if w.Problem != "" {
		return fault.Conflict("ese mundo está dañado y no se puede reiniciar automáticamente: %s", w.Problem)
	}
	if !w.Exists {
		return fault.Conflict("ese mundo todavía no se ha creado: se generará al encender el servidor")
	}
	gone := parts(root, w.Name)
	if r.Dimension != "" {
		gone = existing(root, dimensionPaths(w.Name, r.Dimension))
		if len(gone) == 0 {
			return fault.NotFound("ese mundo no tiene esa dimensión")
		}
	}
	return checkDeletable(ctx, root, gone)
}

// checkDeletable comprueba que las carpetas que se van a borrar no contengan enlaces, archivos
// especiales ni nombres no UTF-8: la copia previa los omite (internal/backup/create.go).
func checkDeletable(ctx context.Context, root *os.Root, dirs []string) error {
	for _, dir := range dirs {
		err := archive.Walk(ctx, root, dir, checkEntry)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return files.Explain(err)
		}
	}
	return nil
}

func checkEntry(full string, info fs.FileInfo) error {
	if !utf8.ValidString(full) {
		return fault.Conflict("el mundo contiene nombres no válidos (no UTF-8) que la copia de seguridad omite; revísalo antes de borrarlo")
	}
	if !info.IsDir() && !info.Mode().IsRegular() {
		return fault.Conflict("el mundo contiene enlaces o archivos especiales que la copia de seguridad omite; quítalos antes de borrarlo")
	}
	return nil
}

func existing(root *os.Root, names []string) []string {
	var out []string
	for _, n := range names {
		if isDir(root, n) {
			out = append(out, n)
		}
	}
	return out
}

// Reset borra un mundo o una de sus dimensiones; el servidor la vuelve a generar al encenderse. La
// instancia tiene que estar apagada y reservada, y la copia previa, hecha.
func (s *Service) Reset(ctx context.Context, root *os.Root, wanted string, r Reset) error {
	if err := s.Check(ctx, root, wanted, r); err != nil {
		return err
	}
	if r.Seed != nil {
		if err := SetSeed(root, wanted, *r.Seed); err != nil {
			return err
		}
	}
	gone := parts(root, r.World)
	if r.Dimension != "" {
		gone = existing(root, dimensionPaths(r.World, r.Dimension))
	}
	tmp, remove, err := content.TempDir(root)
	if err != nil {
		return err
	}
	m := &mover{root: root}
	defer func() {
		if !m.stuck {
			remove() // solo se borra si el cambio terminó o se pudo deshacer
		}
	}()
	defer s.forget(root)
	for i, name := range gone {
		if err := m.move(name, path.Join(tmp, "viejo-"+strconv.Itoa(i))); err != nil {
			return m.undo(err)
		}
	}
	if r.Dimension == "" && !r.DropDatapacks && isDir(root, path.Join(tmp, "viejo-0", packsDir)) {
		if err := root.Mkdir(r.World, dirPerm); err != nil {
			return m.undo(err)
		}
		if err := m.move(path.Join(tmp, "viejo-0", packsDir), path.Join(r.World, packsDir)); err != nil {
			return m.undo(errors.Join(err, root.Remove(r.World)))
		}
	}
	return nil
}

// renameFn se cambia solo en pruebas para simular bloqueos y fallos al deshacer.
var renameFn = func(root *os.Root, from, to string) error { return root.Rename(from, to) }

// mover cambia carpetas de sitio y sabe volver atrás: o se mueven todas o ninguna.
type mover struct {
	root  *os.Root
	done  [][2]string
	stuck bool
	wait  time.Duration
}

// rename insiste un poco: en Windows un antivirus puede tener un archivo abierto un instante.
func (m *mover) rename(from, to string) error {
	wait := m.wait
	if wait == 0 {
		wait = renameWait
	}
	for deadline := time.Now().Add(wait); ; time.Sleep(100 * time.Millisecond) {
		err := renameFn(m.root, from, to)
		if err == nil || errors.Is(err, fs.ErrNotExist) || time.Now().After(deadline) {
			return err
		}
	}
}

func (m *mover) move(from, to string) error {
	if err := m.rename(from, to); err != nil {
		return err
	}
	m.done = append(m.done, [2]string{from, to})
	return nil
}

// undo deshace lo movido y devuelve la causa, que se puede enseñar. Si falla al deshacer,
// marca stuck para no borrar el temporal con el mundo apartado y avisa de restaurar la copia.
func (m *mover) undo(cause error) error {
	for i := len(m.done) - 1; i >= 0; i-- {
		if err := m.rename(m.done[i][1], m.done[i][0]); err != nil {
			m.stuck = true
			return fault.Conflict("el cambio falló (%s) y no se pudo deshacer: restaura la copia de seguridad que se acaba de hacer", fault.Text(files.Explain(cause)))
		}
	}
	return files.Explain(cause)
}

func (s *Service) checkSeed(root *os.Root, wanted, seed string) error {
	mc, file, err := server.Properties(root, wanted)
	if err != nil {
		return err
	}
	_, _, err = changeSeed(mc, file, seed)
	return err
}

// changeSeed valida una semilla. El error es del campo seed, no del ajuste de Minecraft.
func changeSeed(mc string, file props.File, seed string) (props.File, []string, error) {
	next, keys, err := props.Change(mc, file, map[string]string{"level-seed": seed})
	if e, ok := fault.As(err); ok {
		err = fault.Invalid("seed", "la semilla %s", e.Message)
	}
	return next, keys, err
}

// SetSeed elige la semilla del próximo mundo nuevo. No toca los que ya existen.
func SetSeed(root *os.Root, wanted, seed string) error {
	mc, file, err := server.Properties(root, wanted)
	if err != nil {
		return err
	}
	next, keys, err := changeSeed(mc, file, seed)
	if err != nil || len(keys) == 0 {
		return err
	}
	return files.Explain(server.ReplaceFile(root, props.FileName, next.Bytes()))
}

// activate hace que el servidor abra ese mundo.
func activate(root *os.Root, wanted, name string) error {
	mc, file, err := server.Properties(root, wanted)
	if err != nil {
		return err
	}
	if server.LevelName(file) == name {
		return nil
	}
	next, _, err := props.Change(mc, file, map[string]string{"level-name": name})
	if err != nil {
		return err
	}
	return files.Explain(server.ReplaceFile(root, props.FileName, next.Bytes()))
}
