package backup

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/skulls562/colmena/internal/archive"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/install"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/isolate"
	"github.com/skulls562/colmena/internal/store"
	"github.com/skulls562/colmena/internal/task"
	"github.com/skulls562/colmena/internal/template"
	"github.com/skulls562/colmena/internal/testgame"
	"github.com/skulls562/colmena/templates"
)

func TestMain(m *testing.M) {
	isolate.MaybeRunHelper()
	testgame.MaybeRun()
	os.Exit(m.Run())
}

var ctx = context.Background()

const zipTemplate = `
schema: 1
id: con-zip
version: 1.0.0
name: Copia en zip
start: {default: {command: "{{sys.colmena}}", args: [testgame, --startup=1ms]}}
stop: {command: stop, timeout_s: 10}
backup: {format: zip, before: [{command: say guardado, wait: 'nunca aparece', timeout_s: 1}]}
`

// slowTemplate tarda en guardar: una copia que no espere la confirmación se lleva lo viejo.
const slowTemplate = `
schema: 1
id: guarda-lento
version: 1.0.0
name: Guarda despacio
start: {default: {command: "{{sys.colmena}}", args: [testgame, --startup=1ms, --save-delay=300ms]}}
console: {ready: 'Servidor listo'}
stop: {command: stop, timeout_s: 10}
backup: {before: [{command: save al copiar, wait: '\] Mundo guardado$', timeout_s: 15}]}
`

// refusedTemplate pide guardar con una orden que el juego no conoce, como Folia con save-all.
const refusedTemplate = `
schema: 1
id: no-sabe
version: 1.0.0
name: No sabe guardar
start: {default: {command: "{{sys.colmena}}", args: [testgame, --startup=1ms]}}
console: {ready: 'Servidor listo'}
stop: {command: stop, timeout_s: 10}
backup: {before: [{command: guardar, wait: 'nunca aparece', fail: 'Orden desconocida', timeout_s: 600}]}
`

type fixture struct {
	*Service
	t        *testing.T
	data     string
	id       string
	inst     *instance.Instance
	mu       sync.Mutex
	audits   []string
	failures []string
}

func setup(t *testing.T, templateID string) *fixture {
	t.Helper()
	data := t.TempDir()
	db, err := store.Open(filepath.Join(data, "a.db"))
	must(t, err)
	catalog, err := template.LoadCatalog(templates.FS, fstest.MapFS{"zip.yaml": {Data: []byte(zipTemplate)}, "lento.yaml": {Data: []byte(slowTemplate)}, "no-sabe.yaml": {Data: []byte(refusedTemplate)}, "importa.yaml": {Data: []byte(importTemplate)}})
	must(t, err)
	iso, err := isolate.New(isolate.Options{Confine: true})
	must(t, err)
	exe, err := os.Executable()
	must(t, err)
	log := slog.New(slog.DiscardHandler)
	m, err := instance.NewManager(ctx, instance.Options{Store: db, Catalog: catalog, Isolator: iso, Installer: install.New(nil, ""), Log: log, DataDir: data, Exe: exe})
	must(t, err)
	tasks := task.NewRunner(log, m.PublishTask)
	f := &fixture{t: t, data: data}
	f.Service, err = New(Options{Store: db, Manager: m, Tasks: tasks, Log: log, Dir: filepath.Join(data, "backups"),
		Audit: func(user, action, target, detail string, err error) {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.audits = append(f.audits, fmt.Sprintf("%s %s %v", user, action, err == nil))
		},
		Failed: func(id string) {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.failures = append(f.failures, id)
		}})
	must(t, err)
	t.Cleanup(func() {
		tasks.Shutdown()
		c, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		m.Shutdown(c)
		db.Close()
	})
	name, vars := "Mundo de Ñandú", map[string]any(nil)
	if templateID == "testgame" {
		vars = map[string]any{"bots": 0}
	}
	v, err := m.Create(ctx, instance.Input{Name: &name, Template: &templateID, Variables: vars})
	must(t, err)
	f.id = v.ID
	f.inst, err = m.Get(v.ID)
	must(t, err)
	f.until("instalada", func() bool { return f.inst.View().Install.Status == instance.InstallReady })
	return f
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func wantKind(t *testing.T, what string, err error, kind fault.Kind) {
	t.Helper()
	if !fault.Is(err, kind) {
		t.Errorf("%s: %v; quería la clase %d", what, err, kind)
	}
}

func (f *fixture) until(what string, cond func() bool) {
	f.t.Helper()
	for deadline := time.Now().Add(20 * time.Second); !cond(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			f.t.Fatalf("no llegó a: %s", what)
		}
	}
}

func (f *fixture) write(name, content string) {
	f.t.Helper()
	path := filepath.Join(f.inst.Dir(), filepath.FromSlash(name))
	must(f.t, os.MkdirAll(filepath.Dir(path), 0o750))
	must(f.t, os.WriteFile(path, []byte(content), 0o640))
}

func (f *fixture) read(name string) string {
	data, err := os.ReadFile(filepath.Join(f.inst.Dir(), filepath.FromSlash(name)))
	if err != nil {
		return "(no está)"
	}
	return string(data)
}

func (f *fixture) wait(t task.Task, err error) error {
	f.t.Helper()
	must(f.t, err)
	return f.Tasks.Wait(ctx, f.id, t.ID)
}

func (f *fixture) backup(req Request) Backup {
	f.t.Helper()
	req.Reason = ReasonManual
	t, err := f.Create(ctx, f.id, req)
	must(f.t, f.wait(t, err))
	b, err := f.Get(ctx, f.id, t.Ref)
	must(f.t, err)
	return b
}

func (f *fixture) start() {
	f.t.Helper()
	_, err := f.Manager.Start(f.id)
	must(f.t, err)
	must(f.t, f.inst.AwaitReady(ctx))
}

func (f *fixture) file(b Backup) string {
	r, err := f.find(ctx, f.id, b.ID)
	must(f.t, err)
	return filepath.Join(r.Dir, filepath.FromSlash(r.Key))
}

func TestBackupAndRestoreStopped(t *testing.T) {
	f := setup(t, "testgame")
	f.write("mundo/partida.txt", "original")
	f.write("mundo/vacio.txt", "")
	f.write("cache/pesado.bin", "regenerable")
	must(t, os.MkdirAll(filepath.Join(f.inst.Dir(), "vacía"), 0o750))
	b := f.backup(Request{Name: " Antes del parche ", User: "admin"})
	if b.Status != StatusReady || b.Hot || b.Name != "Antes del parche" || b.Format != archive.TarZst || b.Files != 3 || b.Size == 0 || len(b.Warnings) != 0 || b.FinishedAt == nil {
		t.Errorf("%+v", b)
	}
	if name := filepath.Base(f.file(b)); !strings.HasPrefix(name, "mundo-de-and-") || !strings.HasSuffix(name, b.ID+".tar.zst") {
		t.Errorf("nombre %s", name)
	}
	must(t, f.wait(f.Verify(ctx, f.id, b.ID, "admin")))
	if got, _ := f.Get(ctx, f.id, b.ID); got.Verified == nil || !got.Verified.OK {
		t.Errorf("%+v", got.Verified)
	}

	f.write("mundo/partida.txt", "estropeado")
	f.write("mundo/nuevo.txt", "sobra")
	f.write("cache/pesado.bin", "cache nueva")
	must(t, os.RemoveAll(filepath.Join(f.inst.Dir(), "vacía")))
	must(t, f.wait(f.Restore(ctx, f.id, b.ID, RestoreOptions{User: "admin"})))
	if f.read("mundo/partida.txt") != "original" || f.read("mundo/nuevo.txt") != "(no está)" || f.read("mundo/vacio.txt") != "" {
		t.Error("el contenido no volvió a como estaba")
	}
	if f.read("cache/pesado.bin") != "cache nueva" {
		t.Error("restaurar no debe borrar lo que la copia excluye")
	}
	if info, err := os.Stat(filepath.Join(f.inst.Dir(), "vacía")); err != nil || !info.IsDir() {
		t.Error("falta la carpeta vacía")
	}
	if left, _ := os.ReadDir(filepath.Join(f.inst.Dir(), ".colmena")); slices.ContainsFunc(left, func(e os.DirEntry) bool { return e.Name() == "restore" }) {
		t.Error("quedaron restos de la restauración")
	}

	// La copia automática previa permite deshacer la restauración.
	list, err := f.List(ctx, f.id)
	must(t, err)
	if len(list) != 2 || list[0].Reason != ReasonPreRestore || list[0].Status != StatusReady {
		t.Fatalf("%+v", list)
	}
	must(t, f.wait(f.Restore(ctx, f.id, list[0].ID, RestoreOptions{})))
	if f.read("mundo/partida.txt") != "estropeado" || f.read("mundo/nuevo.txt") != "sobra" {
		t.Error("no se pudo deshacer")
	}
	if f.inst.Online() {
		t.Error("no debía encenderse sola")
	}
}

func TestHotBackupAndRestoreWhileRunning(t *testing.T) {
	f := setup(t, "testgame")
	f.start()
	must(t, f.Manager.Command(f.id, "save uno"))
	// Por la consola y no por el archivo: esta confirmación, si llega tarde, valdría para la copia.
	f.until("guardado", func() bool { return consoleHas(f.inst, "] Mundo guardado") })
	if got := f.read("mundo/partida.txt"); got != "uno\n" {
		t.Fatalf("%q", got)
	}
	b := f.backup(Request{})
	// La plantilla manda «save copia» y espera la confirmación antes de copiar.
	if !b.Hot || len(b.Warnings) != 0 || f.read("mundo/partida.txt") != "copia\n" {
		t.Errorf("%+v %q", b, f.read("mundo/partida.txt"))
	}
	f.until("comando posterior", func() bool { return consoleHas(f.inst, "Copia terminada") })
	must(t, f.Manager.Command(f.id, "save dos"))
	f.until("guardado", func() bool { return f.read("mundo/partida.txt") == "dos\n" })

	tk, err := f.Restore(ctx, f.id, b.ID, RestoreOptions{StartAfter: true})
	must(t, err)
	_, err = f.Manager.Stop("nada")
	wantKind(t, "otra instancia", err, fault.KindNotFound)
	must(t, f.Tasks.Wait(ctx, f.id, tk.ID))
	if f.read("mundo/partida.txt") != "copia\n" {
		t.Errorf("%q", f.read("mundo/partida.txt"))
	}
	must(t, f.inst.AwaitReady(ctx))
	if !slices.Contains(f.audits, " backup.restore_end true") {
		t.Errorf("%v", f.audits)
	}
}

// La copia en caliente no empieza hasta que el juego confirma que guardó, y restaurarla
// devuelve justo lo que guardó.
func TestHotBackupWaitsForTheGameToSave(t *testing.T) {
	f := setup(t, "guarda-lento")
	f.write("mundo/partida.txt", "viejo")
	f.write("mundo/región ñ/chunk.bin", "\x00\x01terreno")
	f.start()
	before := f.inst.View()
	b := f.backup(Request{})
	if !b.Hot || len(b.Warnings) != 0 || b.Files != 2 {
		t.Errorf("%+v", b)
	}
	if now := f.inst.View(); now.State != instance.StateRunning || !now.StartedAt.Equal(*before.StartedAt) {
		t.Errorf("la copia no debe reiniciar el juego: %+v", now)
	}
	must(t, f.Manager.Command(f.id, "save después"))
	f.until("guardado", func() bool { return f.read("mundo/partida.txt") == "después\n" })
	f.write("mundo/región ñ/chunk.bin", "roto")
	f.write("mundo/sobra.txt", "x")

	must(t, f.wait(f.Restore(ctx, f.id, b.ID, RestoreOptions{StartAfter: true})))
	for name, want := range map[string]string{"mundo/partida.txt": "al copiar\n", "mundo/región ñ/chunk.bin": "\x00\x01terreno", "mundo/sobra.txt": "(no está)"} {
		if got := f.read(name); got != want {
			t.Errorf("%s: %q; quería %q", name, got, want)
		}
	}
	must(t, f.inst.AwaitReady(ctx))
}

func consoleHas(i *instance.Instance, text string) bool {
	events, sub := i.Subscribe(500)
	sub.Cancel()
	for _, e := range events {
		if e.Line != nil && strings.Contains(e.Line.Text, text) {
			return true
		}
	}
	return false
}

func TestZipAndUnansweredHook(t *testing.T) {
	f := setup(t, "con-zip")
	f.HookSecond = 50 * time.Millisecond // esta plantilla espera algo que nunca llega
	f.write("a.txt", "x")
	f.start()
	b := f.backup(Request{})
	if b.Format != archive.Zip || !b.Hot || len(b.Warnings) != 1 || !strings.Contains(b.Warnings[0], "no confirmó") {
		t.Errorf("%+v", b)
	}
	must(t, f.wait(f.Verify(ctx, f.id, b.ID, "")))
	f.write("a.txt", "y")
	must(t, f.wait(f.Restore(ctx, f.id, b.ID, RestoreOptions{})))
	if f.read("a.txt") != "x" {
		t.Error("zip mal restaurado")
	}
}

func TestRefusedHookDoesNotWait(t *testing.T) {
	f := setup(t, "no-sabe")
	f.start()
	start := time.Now()
	b := f.backup(Request{})
	if len(b.Warnings) != 1 || !strings.Contains(b.Warnings[0], "no confirmó") || time.Since(start) > 30*time.Second {
		t.Errorf("tardó %s: %+v", time.Since(start), b)
	}
}

func TestDamagedBackupNeverTouchesTheInstance(t *testing.T) {
	f := setup(t, "testgame")
	f.write("mundo/partida.txt", "original")
	b := f.backup(Request{})
	f.write("mundo/partida.txt", "actual")
	path := f.file(b)
	data, err := os.ReadFile(path)
	must(t, err)
	data[len(data)/2] ^= 0xff
	must(t, os.WriteFile(path, data, 0o600))
	wantKind(t, "verificar", f.wait(f.Verify(ctx, f.id, b.ID, "")), fault.KindConflict)
	if got, _ := f.Get(ctx, f.id, b.ID); got.Verified == nil || got.Verified.OK || got.Verified.Error == "" {
		t.Errorf("%+v", got.Verified)
	}
	wantKind(t, "restaurar", f.wait(f.Restore(ctx, f.id, b.ID, RestoreOptions{})), fault.KindConflict)
	if f.read("mundo/partida.txt") != "actual" {
		t.Error("una copia dañada tocó la instancia")
	}
	must(t, os.Remove(path))
	wantKind(t, "sin archivo", f.wait(f.Verify(ctx, f.id, b.ID, "")), fault.KindNotFound)
	if list, _ := f.List(ctx, f.id); len(list) != 1 {
		t.Errorf("no debía hacer la copia previa: %+v", list)
	}
}

// TestInspectorChecksEveryFile prueba el manifiesto sin la huella del archivo entero delante.
func TestInspectorChecksEveryFile(t *testing.T) {
	feed := func(files map[string]string, manifest string) error {
		i := newInspector()
		for name, content := range files {
			r, _, err := i.visit(archive.Entry{Name: name}, name, strings.NewReader(content))
			must(t, err)
			_, _ = io.Copy(io.Discard, r)
		}
		if manifest != "" {
			if _, mine, err := i.visit(archive.Entry{}, manifestName, strings.NewReader(manifest)); err != nil || !mine {
				return err
			}
			if _, _, err := i.visit(archive.Entry{}, "tarde", strings.NewReader("")); err == nil {
				t.Error("aceptó un archivo después del manifiesto")
			}
		}
		_, err := i.check()
		return err
	}
	const x = `{"schema":1,"files":[{"path":"a","size":1,"sha256":"2d711642b726b04401627ca9fbac32f5c8530fb1903cc4db02258717921a4881"}]}`
	must(t, feed(map[string]string{"a": "x"}, x))
	for what, err := range map[string]error{
		"contenido": feed(map[string]string{"a": "y"}, x), "de más": feed(map[string]string{"a": "x", "b": ""}, x), "de menos": feed(nil, x),
		"otro nombre": feed(map[string]string{"b": "x"}, x), "sin manifiesto": feed(map[string]string{"a": "x"}, ""),
		"manifiesto roto": feed(nil, "{"), "otra versión": feed(nil, `{"schema":2}`),
	} {
		wantKind(t, what, err, fault.KindConflict)
	}
	for _, bad := range []string{"../x", "/x", "a/../../x", ".colmena/x", "a\x00"} {
		if _, err := ownName(bad); err == nil {
			t.Errorf("%q aceptado", bad)
		}
	}
}

func TestRetentionAndPins(t *testing.T) {
	f := setup(t, "testgame")
	set := defaults()
	set.Keep = 2
	_, err := f.SetSettings(ctx, f.id, set)
	must(t, err)
	pinned := f.backup(Request{Name: "fija", Pinned: true})
	first := f.backup(Request{})
	path := f.file(first)
	for range 2 {
		f.backup(Request{})
	}
	list, _ := f.List(ctx, f.id)
	if len(list) != 3 || list[2].ID != pinned.ID {
		t.Errorf("%d copias", len(list))
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("el archivo de la copia retirada sigue en el disco")
	}
	if !slices.Contains(f.audits, "(colmena) backup.prune true") {
		t.Errorf("%v", f.audits)
	}
	// Restaurar la más vieja con la retención llena no la borra a mitad de camino.
	oldest := list[1]
	must(t, f.wait(f.Restore(ctx, f.id, oldest.ID, RestoreOptions{})))
	if _, err := f.Get(ctx, f.id, oldest.ID); err != nil {
		t.Error("la retención borró la copia que se estaba restaurando")
	}
	no, name := false, "otra"
	if b, err := f.Update(ctx, f.id, pinned.ID, Change{Pinned: &no, Name: &name}); err != nil || b.Pinned || b.Name != "otra" {
		t.Errorf("%+v %v", b, err)
	}
	long := strings.Repeat("a", 61)
	_, err = f.Update(ctx, f.id, pinned.ID, Change{Name: &long})
	wantKind(t, "nombre largo", err, fault.KindInvalid)
	b, err := f.Delete(ctx, f.id, pinned.ID)
	must(t, err)
	_, err = f.Delete(ctx, f.id, b.ID)
	wantKind(t, "borrada", err, fault.KindNotFound)
	_, err = f.Get(ctx, "otra", oldest.ID)
	wantKind(t, "de otra instancia", err, fault.KindNotFound)
}

func TestSettings(t *testing.T) {
	f := setup(t, "testgame")
	if set, err := f.Settings(ctx, f.id); err != nil || set.Keep != defaultKeep || set.Dir != "" {
		t.Fatalf("%+v %v", set, err)
	}
	other := t.TempDir()
	for field, in := range map[string]Settings{
		"keep": {Keep: -1}, "min_free_mb": {MinFreeMB: -1}, "exclude": {Exclude: []string{"../x"}},
	} {
		_, err := f.SetSettings(ctx, f.id, in)
		if e, ok := fault.As(err); !ok || e.Field != field {
			t.Errorf("%s: %v", field, err)
		}
	}
	file := filepath.Join(other, "archivo")
	must(t, os.WriteFile(file, nil, 0o600))
	for _, dir := range []string{"relativa", `\\servidor\copias`, "//servidor/copias", `/\servidor\copias`, filepath.Join(other, "falta"), file, f.inst.Dir(), filepath.Dir(f.inst.Dir()), other + "\n"} {
		_, err := f.SetSettings(ctx, f.id, Settings{Dir: dir})
		if e, ok := fault.As(err); !ok || e.Field != "dir" {
			t.Errorf("%q: %v", dir, err)
		}
	}
	set, err := f.SetSettings(ctx, f.id, Settings{Dir: other, Keep: 5, Exclude: []string{"mapas/**"}})
	must(t, err)
	f.write("mapas/a.png", "x")
	b := f.backup(Request{})
	if !strings.HasPrefix(f.file(b), set.Dir) || b.Files != 1 {
		t.Errorf("%s %+v", f.file(b), b)
	}
	// Al cambiar de carpeta, las copias anteriores siguen siendo accesibles.
	_, err = f.SetSettings(ctx, f.id, Settings{Keep: 5})
	must(t, err)
	obj, _, name, err := f.Open(ctx, f.id, b.ID)
	must(t, err)
	obj.Close()
	if name != filepath.Base(f.file(b)) {
		t.Error(name)
	}
	_, err = f.SetSettings(ctx, "nada", Settings{})
	wantKind(t, "instancia", err, fault.KindNotFound)
}

func TestNoSpaceAndCanceledLeaveNoFiles(t *testing.T) {
	f := setup(t, "testgame")
	set := defaults()
	set.MinFreeMB = maxMinFreeMB
	_, err := f.SetSettings(ctx, f.id, set)
	must(t, err)
	tk, err := f.Create(ctx, f.id, Request{})
	wantKind(t, "espacio", f.wait(tk, err), fault.KindNoSpace)
	if b, _ := f.Get(ctx, f.id, tk.Ref); b.Status != StatusFailed || !strings.Contains(b.Error, "espacio") {
		t.Errorf("%+v", b)
	}
	_, err = f.Update(ctx, f.id, tk.Ref, Change{})
	wantKind(t, "copia fallida", err, fault.KindConflict)

	_, _ = f.SetSettings(ctx, f.id, defaults())
	f.write("grande.bin", strings.Repeat("no se comprime del todo ", 1<<20))
	tk, err = f.Create(ctx, f.id, Request{})
	must(t, err)
	_, err = f.Create(ctx, f.id, Request{})
	wantKind(t, "dos a la vez", err, fault.KindConflict)
	_, err = f.Delete(ctx, f.id, tk.Ref)
	wantKind(t, "borrar a medias", err, fault.KindConflict)
	must(t, f.Tasks.Cancel(f.id, tk.ID))
	if err := f.Tasks.Wait(ctx, f.id, tk.ID); !errors.Is(err, context.Canceled) {
		t.Errorf("%v", err)
	}
	if b, _ := f.Get(ctx, f.id, tk.Ref); b.Status != StatusFailed || b.Error != "cancelada" {
		t.Errorf("%+v", b)
	}
	if left, _ := filepath.Glob(filepath.Join(f.Dir, f.id, "*")); len(left) != 0 {
		t.Errorf("quedaron archivos: %v", left)
	}
	if list, _ := f.List(ctx, f.id); len(list) != 2 {
		t.Errorf("la copia rechazada dejó ficha: %+v", list)
	}
	f.Options.Tasks.Forget(f.id)
}

// Se avisa de las que fallan solas, no de las canceladas ni de las que alguien pidió y vio rechazar.
func TestFailuresAreReported(t *testing.T) {
	f := setup(t, "testgame")
	reported := func() int {
		f.mu.Lock()
		defer f.mu.Unlock()
		n := len(f.failures)
		f.failures = nil
		return n
	}
	f.backup(Request{})
	if n := reported(); n != 0 {
		t.Errorf("avisó %d veces de una copia buena", n)
	}
	f.write("grande.bin", strings.Repeat("no se comprime del todo ", 1<<20))
	tk, err := f.Create(ctx, f.id, Request{})
	must(t, err)
	_, err = f.Create(ctx, f.id, Request{})
	wantKind(t, "ocupada", err, fault.KindConflict)
	if n := reported(); n != 0 {
		t.Errorf("avisó %d veces a quien ya vio el error", n)
	}
	_, err = f.Create(ctx, f.id, Request{Reason: ReasonScheduled})
	wantKind(t, "ocupada", err, fault.KindConflict)
	if n := reported(); n != 1 {
		t.Errorf("la programada que no empezó: %d", n)
	}
	must(t, f.Tasks.Cancel(f.id, tk.ID))
	_ = f.Tasks.Wait(ctx, f.id, tk.ID)
	if n := reported(); n != 0 {
		t.Errorf("la cancelada: %d", n)
	}
	set := defaults()
	set.MinFreeMB = maxMinFreeMB
	_, err = f.SetSettings(ctx, f.id, set)
	must(t, err)
	wantKind(t, "espacio", f.wait(f.Create(ctx, f.id, Request{Reason: ReasonScheduled})), fault.KindNoSpace)
	if n := reported(); n != 1 {
		t.Errorf("la que falló: %d", n)
	}
	must(t, f.save(ctx, f.newRecord(f.inst, defaults(), "", false, ReasonManual, ""), true))
	f.Recover(ctx)
	if n := reported(); n != 1 {
		t.Errorf("la que cortó un apagón: %d", n)
	}
}

func TestFailedBackupsAreForgottenEventually(t *testing.T) {
	f := setup(t, "testgame")
	_, _ = f.SetSettings(ctx, f.id, Settings{MinFreeMB: maxMinFreeMB})
	for range keepFailed + 2 {
		tk, err := f.Create(ctx, f.id, Request{})
		_ = f.wait(tk, err)
	}
	if list, _ := f.List(ctx, f.id); len(list) != keepFailed {
		t.Errorf("%d", len(list))
	}
}

// interrupted deja la carpeta como si se hubiera ido la luz en un punto de la restauración.
func interrupted(t *testing.T, build map[string]string) *os.Root {
	t.Helper()
	dir := t.TempDir()
	for name, content := range build {
		path := filepath.Join(dir, filepath.FromSlash(name))
		must(t, os.MkdirAll(filepath.Dir(path), 0o750))
		must(t, os.WriteFile(path, []byte(content), 0o640))
	}
	must(t, recoverRestore(dir))
	root, err := os.OpenRoot(dir)
	must(t, err)
	t.Cleanup(func() { root.Close() })
	return root
}

func tree(t *testing.T, root *os.Root) string {
	t.Helper()
	var out []string
	must(t, archive.Walk(ctx, root, ".", func(name string, info os.FileInfo) error {
		if info.Mode().IsRegular() {
			data, err := root.ReadFile(name)
			must(t, err)
			out = append(out, name+"="+string(data))
		}
		return nil
	}))
	return strings.Join(out, " ")
}

func TestRecoverAfterPowerLoss(t *testing.T) {
	cases := map[string]struct {
		build map[string]string
		want  string
	}{
		"sin restauración":   {map[string]string{"a": "viejo"}, "a=viejo"},
		"durante extracción": {map[string]string{"a": "viejo", ".colmena/restore/new/a": "nue"}, "a=viejo"},
		"apartando lo viejo": {map[string]string{"b": "viejo", ".colmena/restore/old/a": "viejo", ".colmena/restore/new/a": "nuevo"}, "a=viejo b=viejo"},
		"tras el commit": {map[string]string{".colmena/restore/old/a": "viejo", ".colmena/restore/old/c": "sobra", ".colmena/restore/new/a": "nuevo",
			".colmena/restore/new/b": "nuevo", ".colmena/restore/commit": "{}"}, "a=nuevo b=nuevo"},
		"colocando lo nuevo": {map[string]string{"a": "nuevo", ".colmena/restore/old/a": "viejo", ".colmena/restore/new/b": "nuevo", ".colmena/restore/commit": "{}"}, "a=nuevo b=nuevo"},
		// Sin commit pero con «old» a medio borrar no se llega nunca: el commit se borra el último.
		"borrando lo viejo": {map[string]string{"a": "nuevo", ".colmena/restore/old/b": "viejo", ".colmena/restore/commit": "{}"}, "a=nuevo"},
		"conservando lo excluido": {map[string]string{"a": "nuevo", ".colmena/restore/old/cache/x": "c", ".colmena/restore/old/a": "viejo", ".colmena/restore/old/d/lock": "l",
			".colmena/restore/commit": `{"exclude":["cache/"],"skipped":["d/lock"]}`}, "a=nuevo cache/x=c d/lock=l"},
	}
	for name, c := range cases {
		if got := tree(t, interrupted(t, c.build)); got != c.want {
			t.Errorf("%s: %q; quería %q", name, got, c.want)
		}
	}
}

func TestSwapRollsBack(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	must(t, err)
	defer root.Close()
	for name, content := range map[string]string{"a": "viejo", "b": "viejo", ".colmena/restore/new/a": "nuevo", ".colmena/restore/new/b": "nuevo"} {
		must(t, root.MkdirAll(filepath.ToSlash(filepath.Dir(name)), 0o750))
		must(t, root.WriteFile(name, []byte(content), 0o640))
	}
	// Una carpeta donde debía ir la marca hace fallar el cambio después de apartar lo viejo.
	must(t, root.MkdirAll(commitFile+"/x", 0o750))
	untouched, err := swap(root, plan{})
	if err == nil || !untouched {
		t.Fatalf("%v %v", untouched, err)
	}
	if a, _ := root.ReadFile("a"); string(a) != "viejo" {
		t.Error("no volvió a como estaba")
	}
	must(t, root.RemoveAll(commitFile))
	must(t, root.WriteFile(commitFile, []byte("{}"), 0o640))
	must(t, root.MkdirAll(oldDir, 0o750))
	_, err = moveAll(root, []string{"a", "b"}, ".", oldDir)
	must(t, err)
	_, err = moveAll(root, []string{"a"}, newDir, ".")
	must(t, err)
	if untouched, _ := undo(root, []string{"a"}, []string{"a", "b"}, errors.New("x")); !untouched {
		t.Error("undo")
	}
	if got := tree(t, root); got != "a=viejo b=viejo" {
		t.Error(got)
	}
}

func TestRecoverMarksUnfinishedBackups(t *testing.T) {
	f := setup(t, "testgame")
	r := f.newRecord(f.inst, defaults(), "", false, ReasonManual, "")
	must(t, f.save(ctx, r, true))
	part := filepath.Join(f.Dir, filepath.FromSlash(r.Key)+partSuffix)
	must(t, os.MkdirAll(filepath.Dir(part), 0o700))
	must(t, os.WriteFile(part, nil, 0o600))
	f.Recover(ctx)
	if b, _ := f.Get(ctx, f.id, r.ID); b.Status != StatusFailed || b.FinishedAt == nil {
		t.Errorf("%+v", b)
	}
	if _, err := os.Stat(part); err == nil {
		t.Error("quedó el archivo a medias")
	}
	// Una restauración imposible de ordenar bloquea la instancia en vez de encenderla a medias.
	f.write(".colmena/restore/commit", "basura")
	f.Recover(ctx)
	_, err := f.Manager.Start(f.id)
	wantKind(t, "a medias", err, fault.KindConflict)
}

func TestStartingDuringAColdBackupIsReported(t *testing.T) {
	f := setup(t, "testgame")
	f.write("a", "x")
	f.start()
	root, err := os.OpenRoot(f.inst.Dir())
	must(t, err)
	defer root.Close()
	c := &copier{ctx: ctx, inst: f.inst, root: root}
	must(t, c.write(archive.Zip, io.Discard))
	if len(c.warnings) != 1 || !strings.Contains(c.warnings[0], "se encendió") {
		t.Errorf("%v", c.warnings)
	}
	for range 2 * maxWarnings {
		c.warn("x")
	}
	if len(c.warnings) != maxWarnings {
		t.Errorf("%d avisos", len(c.warnings))
	}
}

// TestPowerLossAtEveryStep corta la restauración justo antes de cada cambio en el disco, y
// también el arreglo posterior, y comprueba que siempre queda entero lo viejo o lo nuevo.
func TestPowerLossAtEveryStep(t *testing.T) {
	const before, after = "a=viejo b=viejo cache/x=viejo d/y=viejo", "a=nuevo c=nuevo cache/x=viejo d/y=nuevo"
	defer func() { beforeMove = func() {} }()
	type outage struct{}
	// cutting ejecuta do y corta la luz en el paso n; dice si llegó a cortar.
	cutting := func(n int, do func()) (cut bool) {
		step := 0
		beforeMove = func() {
			if step++; step == n {
				panic(outage{})
			}
		}
		defer func() {
			beforeMove = func() {}
			if v := recover(); v != nil {
				if _, ok := v.(outage); !ok {
					panic(v)
				}
				cut = true
			}
		}()
		do()
		return false
	}
	results := map[string]int{}
	for first := 1; ; first++ {
		root, err := os.OpenRoot(t.TempDir())
		must(t, err)
		for name, content := range map[string]string{"a": "viejo", "b": "viejo", "cache/x": "viejo", "d/y": "viejo", newDir + "/a": "nuevo", newDir + "/c": "nuevo", newDir + "/d/y": "nuevo"} {
			must(t, root.MkdirAll(filepath.ToSlash(filepath.Dir(name)), 0o750))
			must(t, root.WriteFile(name, []byte(content), 0o640))
		}
		cut := cutting(first, func() {
			_, err := swap(root, plan{Exclude: []string{"cache/"}})
			must(t, err)
		})
		for second := 1; cutting(second, func() { must(t, recoverRoot(root)) }); second++ {
		}
		got := tree(t, root)
		results[got]++
		if (got != before && got != after) || (!cut && got != after) {
			t.Fatalf("corte en el paso %d: %q", first, got)
		}
		root.Close()
		if !cut {
			break
		}
	}
	if results[before] < 3 || results[after] < 3 {
		t.Errorf("la prueba no cubrió los dos lados: %v", results)
	}
}

// TestNewExclusionsAreBackedUpBeforeRestoring: lo que se excluyó después de hacer la copia no
// lo conserva la restauración, así que tiene que estar en la copia previa.
func TestNewExclusionsAreBackedUpBeforeRestoring(t *testing.T) {
	f := setup(t, "testgame")
	f.write("mapas/a", "de entonces")
	b := f.backup(Request{})
	set := defaults()
	set.Exclude = []string{"mapas/**"}
	_, err := f.SetSettings(ctx, f.id, set)
	must(t, err)
	f.write("mapas/a", "de ahora")
	f.write("mapas/nuevo", "solo ahora")
	must(t, f.wait(f.Restore(ctx, f.id, b.ID, RestoreOptions{})))
	if f.read("mapas/a") != "de entonces" {
		t.Error(f.read("mapas/a"))
	}
	list, _ := f.List(ctx, f.id)
	if list[0].Reason != ReasonPreRestore || list[0].Files != 3 {
		t.Fatalf("la copia previa no tiene los mapas: %+v", list[0])
	}
	must(t, f.wait(f.Restore(ctx, f.id, list[0].ID, RestoreOptions{})))
	if f.read("mapas/nuevo") != "solo ahora" {
		t.Error("se perdieron datos sin respaldo")
	}
}

// TestExcludedDataIsNeverLost: lo excluido choca con lo que trae la copia y acaba en la papelera.
func TestExcludedDataIsNeverLost(t *testing.T) {
	root := interrupted(t, map[string]string{
		"datos": "la copia trae un archivo", ".colmena/restore/old/datos/cache/x": "excluido", ".colmena/restore/old/cache/y": "viejo",
		"cache/z": "ya había una", ".colmena/restore/commit": `{"exclude":["cache/"],"user":"admin"}`})
	if got := tree(t, root); !strings.Contains(got, "cache/y=viejo cache/z=ya había una") || !strings.Contains(got, "/item/x=excluido") || !strings.Contains(got, `"path":"datos/cache"`) {
		t.Error(got)
	}
	if _, err := root.Lstat(restoreDir); err == nil {
		t.Error("no terminó de limpiar")
	}
}

// TestHalfRestoredInstanceStaysBlocked: ni a mano ni sola se enciende sobre datos a medias.
func TestHalfRestoredInstanceStaysBlocked(t *testing.T) {
	f := setup(t, "testgame")
	f.write("a", "x")
	b := f.backup(Request{})
	f.write(".colmena/restore/commit", "basura")
	if err := f.wait(f.Restore(ctx, f.id, b.ID, RestoreOptions{StartAfter: true})); err == nil {
		t.Fatal("restauró encima de otra a medias")
	}
	if f.inst.Online() {
		t.Error("se encendió sola")
	}
	_, err := f.Manager.Start(f.id)
	wantKind(t, "encender", err, fault.KindConflict)
	_, err = f.inst.Use()
	wantKind(t, "tocar archivos", err, fault.KindConflict)
}

func TestRetentionCountsEachReasonApart(t *testing.T) {
	f := setup(t, "testgame")
	set := defaults()
	set.Keep = 1
	_, err := f.SetSettings(ctx, f.id, set)
	must(t, err)
	tk, err := f.Create(ctx, f.id, Request{Reason: ReasonScheduled})
	must(t, f.wait(tk, err))
	for range 3 {
		f.backup(Request{})
	}
	if _, err := f.Get(ctx, f.id, tk.Ref); err != nil {
		t.Error("las copias a mano echaron a la programada")
	}
	if list, _ := f.List(ctx, f.id); len(list) != 2 {
		t.Errorf("%d copias", len(list))
	}
}

func TestRecoverPreservesViejoWorld(t *testing.T) {
	f := setup(t, "testgame")
	f.write(".colmena/tmp/fallido/viejo-world/level.dat", "salvado")
	f.write(".colmena/tmp/sobra/x", "1")
	f.Recover(ctx)
	if got := f.read(".colmena/tmp/fallido/viejo-world/level.dat"); got != "salvado" {
		t.Errorf("Recover borró el mundo apartado viejo-*: %q", got)
	}
	if got := f.read(".colmena/tmp/sobra/x"); got != "(no está)" {
		t.Errorf("Recover no limpió temporales normales: %q", got)
	}
}
