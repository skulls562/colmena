package instance

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/fault"
)

type recorder struct {
	mu   sync.Mutex
	list []Event
}

func (r *recorder) add(e Event) { r.mu.Lock(); defer r.mu.Unlock(); r.list = append(r.list, e) }
func (r *recorder) has(k EventKind, player string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.ContainsFunc(r.list, func(e Event) bool { return e.Kind == k && e.Player == player })
}
func (r *recorder) line(text string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.ContainsFunc(r.list, func(e Event) bool { return e.Kind == EventLine && regexpEnd(e.Text, text) })
}
func regexpEnd(s, end string) bool { return len(s) >= len(end) && s[len(s)-len(end):] == end }

func TestReservations(t *testing.T) {
	f := setup(t)
	id := f.create(Input{})
	i, _ := f.Get(id)
	if i.Dir() != f.view(id).Dir || i.Template().ID != "testgame" || !slices.Contains(f.IDs(), id) {
		t.Error("datos básicos incorrectos")
	}
	if !f.Contains(filepath.Join(i.Dir(), "x")) || f.Contains(f.dir) {
		t.Error("Contains")
	}
	using, err := i.Use()
	if err != nil {
		t.Fatal(err)
	}
	_, err = i.Seize("restaurando")
	wantKind(t, err, fault.KindConflict, "")
	wantKind(t, f.Delete(ctx, id), fault.KindConflict, "")
	_, err = f.Reinstall(id)
	wantKind(t, err, fault.KindConflict, "")
	using()
	using() // soltar dos veces no descuadra la cuenta

	// Con el juego encendido, reservar impide que vuelva a arrancar tras apagarse.
	if _, err := f.Start(id); err != nil {
		t.Fatal(err)
	}
	if err := i.AwaitReady(ctx); err != nil {
		t.Fatal(err)
	}
	release, err := i.Seize("se está restaurando una copia")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Restart(id); err != nil {
		t.Fatal(err)
	}
	if err := i.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if i.Online() {
		t.Error("sigue encendida")
	}
	time.Sleep(100 * time.Millisecond)
	_, err = f.Start(id)
	wantKind(t, err, fault.KindConflict, "")
	_, err = i.Use()
	wantKind(t, err, fault.KindConflict, "")
	wantKind(t, f.Delete(ctx, id), fault.KindConflict, "")
	release()
	if err := i.Drain(ctx); err != nil {
		t.Errorf("apagar lo apagado: %v", err)
	}
	wantKind(t, i.AwaitReady(ctx), fault.KindConflict, "")
	if err := f.Delete(ctx, id); err != nil {
		t.Fatal(err)
	}
	_, err = i.Use()
	wantKind(t, err, fault.KindNotFound, "")
	_, err = i.Seize("x")
	wantKind(t, err, fault.KindNotFound, "")
}

func TestAwaitHonorsContext(t *testing.T) {
	f := setup(t)
	id := f.create(Input{Variables: map[string]any{"hang": true}})
	i, _ := f.Get(id)
	_, _ = f.Start(id)
	f.state(id, StateRunning)
	c, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()
	if err := i.Drain(c); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("%v", err)
	}
}

func TestEvents(t *testing.T) {
	f := setup(t)
	var r recorder
	f.Observe(r.add)
	id := f.create(Input{Variables: map[string]any{"token": "supersecreto"}})
	_, _ = f.Start(id)
	f.until(id, "eventos de encendido", func(View) bool { return r.has(EventReady, "") })
	for _, c := range []string{"join Ana", "leave Ana", "token"} {
		if err := f.Command(id, c); err != nil {
			t.Fatal(err)
		}
	}
	f.until(id, "eventos de jugador", func(View) bool {
		return r.has(EventJoin, "Ana") && r.has(EventLeave, "Ana") && r.line("El token es ***")
	})
	_, _ = f.Restart(id)
	f.until(id, "segundo encendido", func(v View) bool { return v.State == StateRunning })
	if r.has(EventStopped, "") {
		t.Error("un reinicio no es una parada")
	}
	_ = f.Command(id, "crash")
	f.until(id, "caída", func(View) bool { return r.has(EventCrashed, "") })
	_, _ = f.Start(id)
	f.state(id, StateRunning)
	_, _ = f.Stop(id)
	f.until(id, "parada", func(View) bool { return r.has(EventStopped, "") })
	if err := f.Delete(ctx, id); err != nil || !r.has(EventDeleted, "") {
		t.Errorf("%v", err)
	}
}

func TestTimezone(t *testing.T) {
	f := setup(t)
	id := f.create(Input{Timezone: ptr("America/Bogota")})
	i, _ := f.Get(id)
	if i.Location().String() != "America/Bogota" || f.view(id).Timezone != "America/Bogota" {
		t.Errorf("%v", i.Location())
	}
	for _, bad := range []string{"Local", "Marte/Base", "../etc/passwd"} {
		_, err := f.Update(ctx, id, Input{Timezone: &bad})
		wantKind(t, err, fault.KindInvalid, "timezone")
	}
	if _, err := f.Update(ctx, id, Input{Timezone: ptr("")}); err != nil || i.Location() != time.Local {
		t.Errorf("volver a la del sistema: %v", err)
	}
	if i.HasSecrets() || i.Orphan() {
		t.Error("no tiene secretos")
	}
	i.mu.Lock()
	i.setTemplate(nil, false)
	i.mu.Unlock()
	if !i.HasSecrets() || !i.Orphan() {
		t.Error("sin plantilla no se sabe qué es secreto: hay que suponer que sí")
	}
}

// Contains compara rutas resueltas: la carpeta de datos puede estar escrita con un enlace o con un
// nombre corto 8.3 («RUNNER~1») y la ruta a comprobar ya viene resuelta, o al revés.
func TestContainsResolvesLinks(t *testing.T) {
	real := t.TempDir()
	if err := os.MkdirAll(filepath.Join(real, "instances", "x"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(real, "copias"), 0o750); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(real, alias); err != nil {
		t.Skip("este sistema no deja crear enlaces simbólicos:", err)
	}
	for name, data := range map[string]string{"datos con enlace": alias, "datos resueltos": real} {
		m := &Manager{opts: Options{DataDir: data}}
		for path, want := range map[string]bool{
			filepath.Join(real, "instances"):          true,
			filepath.Join(real, "instances", "x"):     true,
			filepath.Join(alias, "instances", "x"):    true,
			filepath.Join(real, "instances", "nueva"): true,
			filepath.Join(real, "copias"):             false,
			real:                                      false,
		} {
			if got := m.Contains(path); got != want {
				t.Errorf("%s: Contains(%s) = %v, quería %v", name, path, got, want)
			}
		}
	}
}

// Una ruta que aún no existe debe quedar en la misma forma que la raíz ya resuelta, y las salidas
// con «..» no cuentan como dentro.
func TestContainsMissingAndDotDot(t *testing.T) {
	real := t.TempDir()
	if err := os.MkdirAll(filepath.Join(real, "instances", "x"), 0o750); err != nil {
		t.Fatal(err)
	}
	m := &Manager{opts: Options{DataDir: real}}
	inst := filepath.Join(real, "instances")
	for path, want := range map[string]bool{
		filepath.Join(inst, "nueva"):                      true,
		filepath.Join(inst, "nueva", "honda", "aun"):      true,
		filepath.Join(inst, "x", "..", "nueva"):           true,
		filepath.Join(inst, ".."):                         false,
		filepath.Join(inst, "x", "..", "..", "copias"):    false,
		filepath.Join(inst, "..", "instances-otra"):       false,
		filepath.Join(real, "copias", "no", "existe"):     false,
		filepath.Join(inst, "x", "..", "..", "instances"): true,
	} {
		if got := m.Contains(path); got != want {
			t.Errorf("Contains(%s) = %v, quería %v", path, got, want)
		}
	}
}

func TestContainsMissingUnderLink(t *testing.T) {
	real := t.TempDir()
	if err := os.MkdirAll(filepath.Join(real, "instances"), 0o750); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(real, alias); err != nil {
		t.Skip("este sistema no deja crear enlaces simbólicos:", err)
	}
	m := &Manager{opts: Options{DataDir: real}}
	if !m.Contains(filepath.Join(alias, "instances", "nueva", "honda")) || m.Contains(filepath.Join(alias, "copias", "nueva")) {
		t.Error("una ruta inexistente bajo un enlace debe resolverse por su ancestro existente")
	}
	m = &Manager{opts: Options{DataDir: alias}}
	if !m.Contains(filepath.Join(real, "instances", "nueva")) {
		t.Error("datos con enlace y ruta inexistente resuelta")
	}
}
