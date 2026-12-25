package instance

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/store"
	"github.com/skulls562/colmena/internal/task"
)

// anywhere deja elegir cualquier carpeta: las reglas de Windows se prueban en internal/app.
type anywhere struct{}

func (anywhere) Check(dir string) (string, error) { return resolved(dir), nil }
func (anywhere) Prepare(dir string) error         { return os.MkdirAll(dir, 0o750) }

func placed(t *testing.T) (f *fixture, disk string) {
	f = setup(t)
	f.opts.Places = anywhere{}
	disk = resolved(t.TempDir())
	return f, disk
}

func (f *fixture) move(id, dir string) error {
	f.t.Helper()
	v, err := f.PlanMove(ctx, id, dir)
	if err != nil {
		return err
	}
	defer v.Close()
	return v.Run(ctx, nil)
}

func read(t *testing.T, parts ...string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(parts...))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func put(t *testing.T, text string, parts ...string) string {
	t.Helper()
	name := filepath.Join(parts...)
	if err := errors.Join(os.MkdirAll(filepath.Dir(name), 0o750), os.WriteFile(name, []byte(text), 0o640)); err != nil {
		t.Fatal(err)
	}
	return name
}

func gone(t *testing.T, dir string) {
	t.Helper()
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("%s sigue ahí (%v)", dir, err)
	}
}

func (f *fixture) config(id string) Config {
	i, _ := f.Get(id)
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.cfg
}

func TestMoveCopiesChecksAndOnlyThenDeletes(t *testing.T) {
	f, disk := placed(t)
	id := f.create(Input{})
	old := f.view(id).Dir
	world := put(t, "mundo", old, "world", "region", "r.0.0.mca")
	put(t, "viejo", old, ".colmena", "trash", "x", "a.txt")
	when := time.Now().Add(-48 * time.Hour).Truncate(time.Second)
	if err := errors.Join(os.Chtimes(world, when, when), os.Chmod(world, 0o440), os.Mkdir(filepath.Join(old, "vacia"), 0o750)); err != nil {
		t.Fatal(err)
	}
	f.must(f.Start(id))
	wantKind(t, f.move(id, filepath.Join(disk, "Mundo")), fault.KindConflict, "")
	f.must(f.Stop(id))
	f.state(id, StateStopped)

	to := filepath.Join(disk, "Mundo")
	if err := f.move(id, to); err != nil {
		t.Fatal(err)
	}
	if v := f.view(id); v.Dir != to || f.config(id).Move != (Move{}) {
		t.Errorf("%s %+v", v.Dir, f.config(id))
	}
	if read(t, to, "world", "region", "r.0.0.mca") != "mundo" || read(t, to, ".colmena", "trash", "x", "a.txt") != "viejo" {
		t.Error("no llegó todo")
	}
	if info, err := os.Stat(filepath.Join(to, "world", "region", "r.0.0.mca")); err != nil || !info.ModTime().Equal(when) {
		t.Errorf("fecha: %v %v", info, err)
	}
	if _, err := os.Stat(filepath.Join(to, "vacia")); err != nil {
		t.Error(err)
	}
	gone(t, old)
	f.must(f.Start(id))
	f.state(id, StateRunning)
	f.must(f.Stop(id))
	f.state(id, StateStopped)

	// De vuelta a la de siempre, y a la papelera de al lado si se borra desde fuera.
	if err := f.move(id, ""); err != nil || f.view(id).Dir != old || f.config(id).Dir != "" {
		t.Fatal(err, f.view(id).Dir)
	}
	gone(t, to)
	wantKind(t, f.move(id, ""), fault.KindConflict, "")
	if err := f.move(id, to); err != nil {
		t.Fatal(err)
	}
	if !f.Contains(filepath.Join(to, "world")) || f.Contains(disk) {
		t.Error("una carpeta elegida también es de las instancias")
	}
	if err := f.Delete(ctx, id); err != nil {
		t.Fatal(err)
	}
	if kept, _ := filepath.Glob(filepath.Join(disk, trashName, id+"-*", "world", "region", "r.0.0.mca")); len(kept) != 1 {
		t.Error("lo borrado debe quedar en la papelera de su disco")
	}
}

func TestMoveLeavesTheServerWhereItWasIfItFails(t *testing.T) {
	f, disk := placed(t)
	id := f.create(Input{})
	from, to := f.view(id).Dir, filepath.Join(disk, "Mundo")
	put(t, "mundo", from, "world", "level.dat")

	v, err := f.PlanMove(ctx, id, to)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.Start(id)
	wantKind(t, err, fault.KindConflict, "")
	wantKind(t, f.Delete(ctx, id), fault.KindConflict, "")
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err := v.Run(canceled, nil); !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
	v.Close()
	gone(t, to)

	// Una copia que no sale igual, o un original que cambia, nunca se dan por buenos.
	src, _ := os.OpenRoot(from)
	defer src.Close()
	for name, spoil := range map[string]func(dir string){
		"copia dañada":    func(dir string) { put(t, "mundx", dir, "world", "level.dat") },
		"sobra algo":      func(dir string) { put(t, "x", dir, "world", "otro") },
		"cambió original": func(string) { put(t, "nuevo mundo", from, "world", "level.dat") },
	} {
		dir := t.TempDir()
		dst, _ := os.OpenRoot(dir)
		list, _, err := walk(ctx, src)
		if err = errors.Join(err, copyTree(ctx, src, dst, list, &task.Progress{})); err != nil {
			t.Fatal(err)
		}
		if err := verifyTree(ctx, src, dst, list, nil); err != nil {
			t.Error(err)
		}
		spoil(dir)
		if err := verifyTree(ctx, src, dst, list, nil); err == nil {
			t.Errorf("%s: se dio por buena", name)
		}
		dst.Close()
	}
	if f.view(id).Dir != from || f.config(id).Move != (Move{}) {
		t.Errorf("%+v", f.config(id))
	}
	f.must(f.Start(id))
}

// TestMoveSurvivesAPowerCut deja la mudanza como la dejaría un apagón en cada punto y arranca de nuevo.
func TestMoveSurvivesAPowerCut(t *testing.T) {
	f, disk := placed(t)
	id := f.create(Input{})
	from, to := f.view(id).Dir, filepath.Join(disk, "Mundo")
	put(t, "mundo", from, "world", "level.dat")
	i, _ := f.Get(id)
	state := func(dir string, mv Move) {
		i.mu.Lock()
		defer i.mu.Unlock()
		if err := i.saveMove(dir, mv); err != nil {
			t.Fatal(err)
		}
		i.dir = f.newInstance(id, i.cfg, i.createdAt, i.createdAt).dir
	}
	state("", Move{To: to})
	if _, err := f.openPlace(to, id); err != nil {
		t.Fatal(err)
	}
	put(t, "mun", to, "world", "level.dat")
	f.finishMoves()
	gone(t, to)
	if read(t, from, "world", "level.dat") != "mundo" {
		t.Error("se perdió el original")
	}

	if _, err := f.openPlace(to, id); err != nil {
		t.Fatal(err)
	}
	put(t, "mundo", to, "world", "level.dat")
	state(to, Move{Old: from})
	f.finishMoves()
	gone(t, from)
	if read(t, to, "world", "level.dat") != "mundo" || f.config(id).Move != (Move{}) {
		t.Error("no terminó la mudanza")
	}

	// Sin la marca de este servidor, o si es la que está en uso, no se borra nada.
	other := filepath.Join(disk, "fotos")
	put(t, "foto", other, "a.jpg")
	for _, dir := range []string{other, to, disk} {
		state(to, Move{Old: dir})
		if err := f.finishMove(i); err == nil {
			t.Errorf("borró %s", dir)
		}
	}
	if read(t, other, "a.jpg") != "foto" || read(t, to, "world", "level.dat") != "mundo" {
		t.Error("borró lo que no debía")
	}
	state(to, Move{})

	// Con el disco desconectado no se enciende: empezaría un mundo nuevo.
	if err := os.Rename(to, to+"-fuera"); err != nil {
		t.Fatal(err)
	}
	_, err := f.Start(id)
	wantKind(t, err, fault.KindConflict, "")
	gone(t, to)
}

// TestFinishMoveKeepsOldWhenDestinationIsMissing comprueba que un fallo o desconexión del destino nunca destruye el original.
func TestFinishMoveKeepsOldWhenDestinationIsMissing(t *testing.T) {
	f, disk := placed(t)
	id := f.create(Input{})
	from, to := f.view(id).Dir, filepath.Join(disk, "Mundo")
	put(t, "mundo", from, "world", "level.dat")
	if _, err := f.openPlace(to, id); err != nil {
		t.Fatal(err)
	}
	put(t, "mundo", to, "world", "level.dat")
	i, _ := f.Get(id)
	i.mu.Lock()
	if err := i.saveMove(to, Move{Old: from}); err != nil {
		i.mu.Unlock()
		t.Fatal(err)
	}
	i.dir = to
	i.mu.Unlock()

	// Destino ausente (disco desconectado tras apagón): no se borra el original ni se limpia Move.Old.
	away := to + "-fuera"
	if err := os.Rename(to, away); err != nil {
		t.Fatal(err)
	}
	f.finishMoves()
	if read(t, from, "world", "level.dat") != "mundo" || f.config(id).Move.Old != from {
		t.Fatalf("se tocó el original sin destino: %+v", f.config(id).Move)
	}

	// Destino vacío sin marca de la instancia: tampoco se borra el original.
	if err := os.Mkdir(to, 0o750); err != nil {
		t.Fatal(err)
	}
	f.finishMoves()
	if read(t, from, "world", "level.dat") != "mundo" || f.config(id).Move.Old != from {
		t.Fatalf("se tocó el original con destino incompleto: %+v", f.config(id).Move)
	}

	// Al volver el destino completo, la limpieza termina y borra el anterior.
	if err := os.Remove(to); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(away, to); err != nil {
		t.Fatal(err)
	}
	f.finishMoves()
	gone(t, from)
	if read(t, to, "world", "level.dat") != "mundo" || f.config(id).Move != (Move{}) {
		t.Fatalf("no terminó al volver el destino: %+v", f.config(id).Move)
	}
}

func TestMoveCloseBeforeOpenDoesNotTrapOrDelete(t *testing.T) {
	f, disk := placed(t)
	id := f.create(Input{})

	// Carpeta vacía existente si falla antes de Run: no se borra ni deja Move.To colgado.
	empty := filepath.Join(disk, "Vacia")
	if err := os.Mkdir(empty, 0o750); err != nil {
		t.Fatal(err)
	}
	v, err := f.PlanMove(ctx, id, empty)
	if err != nil {
		t.Fatal(err)
	}
	v.Close()
	if _, err := os.Stat(empty); err != nil {
		t.Errorf("se borró la carpeta vacía existente: %v", err)
	}
	if mv := f.config(id).Move; mv != (Move{}) {
		t.Errorf("quedó Move colgado: %+v", mv)
	}

	// Si aparece un archivo ajeno en destino antes de openPlace, no se toca y Move.To se limpia.
	taken := filepath.Join(disk, "Ocupada")
	v, err = f.PlanMove(ctx, id, taken)
	if err != nil {
		t.Fatal(err)
	}
	put(t, "ajeno", taken, "nota.txt")
	if err := v.Run(ctx, nil); err == nil {
		t.Fatal("debió fallar porque la carpeta ya no está vacía")
	}
	v.Close()
	if read(t, taken, "nota.txt") != "ajeno" {
		t.Error("se borró un archivo ajeno")
	}
	if mv := f.config(id).Move; mv != (Move{}) {
		t.Errorf("Move.To quedó bloqueado: %+v", mv)
	}
}

func TestChosenFolders(t *testing.T) {
	f, disk := placed(t)
	servers := filepath.Join(disk, "Servidores")
	if err := f.SetServersDir(ctx, servers); err != nil {
		t.Fatal(err)
	}
	inside := f.create(Input{Name: ptr("Mi Mundo ñ!")})
	if dir := f.view(inside).Dir; filepath.Dir(dir) != servers || !strings.HasPrefix(filepath.Base(dir), "mi-mundo") || !strings.HasSuffix(dir, inside) {
		t.Error(dir)
	}
	own := f.create(Input{Dir: ptr(filepath.Join(disk, "Propia"))})
	copies := filepath.Join(disk, "copias")
	if err := f.store.PutDoc(ctx, store.BackupSettings, store.Doc{ID: own, InstanceID: own, Data: []byte(`{"dir":` + quoted(copies) + `}`), CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	put(t, "x", disk, "llena", "a.txt")
	for what, dir := range map[string]string{
		"no vacía": filepath.Join(disk, "llena"), "dentro de otra": filepath.Join(disk, "Propia", "mods"), "la misma": filepath.Join(disk, "Propia"),
		"alrededor": disk, "datos": filepath.Join(f.dir, "x"), "alrededor de datos": filepath.Dir(f.dir), "copias": filepath.Join(copies, "a"), "la de todos": servers,
	} {
		_, err := f.Create(ctx, Input{Name: ptr("x"), Template: ptr("testgame"), Dir: &dir})
		if !fault.Is(err, fault.KindInvalid) {
			t.Errorf("%s: %v", what, err)
		}
		if what != "la de todos" && !fault.Is(f.SetServersDir(ctx, dir), fault.KindInvalid) {
			t.Errorf("%s vale para todos", what)
		}
	}
	if err := f.SetServersDir(ctx, servers); err != nil {
		t.Errorf("volver a elegir la misma: %v", err)
	}
	if _, err := f.Update(ctx, own, Input{Dir: ptr(disk)}); !fault.Is(err, fault.KindInvalid) {
		t.Error(err)
	}
	// Sin su disco no se crea en otro sitio.
	if err := os.Rename(servers, servers+"-fuera"); err != nil {
		t.Fatal(err)
	}
	_, err := f.Create(ctx, Input{Name: ptr("x"), Template: ptr("testgame")})
	wantKind(t, err, fault.KindConflict, "")
	if err := os.Rename(servers+"-fuera", servers); err != nil {
		t.Fatal(err)
	}
	if err := f.SetServersDir(ctx, ""); err != nil {
		t.Fatal(err)
	}
	if dir, custom := f.ServersDir(); custom || dir != filepath.Join(f.dir, "instances") {
		t.Error(dir)
	}
	trash, err := f.discard(ctx, own)
	if err != nil || filepath.Dir(trash) != filepath.Join(disk, trashName) {
		t.Errorf("%s %v", trash, err)
	}
}

func quoted(s string) string { return `"` + strings.ReplaceAll(s, `\`, `\\`) + `"` }
