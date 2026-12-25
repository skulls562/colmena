package restart

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/console"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/install"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/isolate"
	"github.com/skulls562/colmena/internal/store"
	"github.com/skulls562/colmena/internal/template"
	"github.com/skulls562/colmena/internal/testgame"
	"github.com/skulls562/colmena/templates"
)

func TestMain(m *testing.M) {
	isolate.MaybeRunHelper()
	testgame.MaybeRun()
	os.Exit(m.Run())
}

// cycle hace lo mismo que schedule.Live, que no se puede usar aquí porque depende de este paquete.
type cycle struct{ m *instance.Manager }

func (c cycle) Stop(ctx context.Context, id string) error {
	i, err := c.m.Get(id)
	if err != nil {
		return err
	}
	return i.Drain(ctx)
}

func (c cycle) Start(ctx context.Context, id string) error {
	i, err := c.m.Get(id)
	if err != nil {
		return err
	}
	if _, err := c.m.Start(id); err != nil {
		return err
	}
	return i.AwaitReady(ctx)
}

// Con un proceso de verdad: el aviso llega a la consola del juego, que lo repite en el chat.
func TestLive(t *testing.T) {
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	catalog, err := template.LoadCatalog(templates.FS)
	if err != nil {
		t.Fatal(err)
	}
	iso, err := isolate.New(isolate.Options{Confine: true})
	if err != nil {
		t.Fatal(err)
	}
	exe, _ := os.Executable()
	m, err := instance.NewManager(ctx, instance.Options{Store: db, Catalog: catalog, Isolator: iso, Installer: install.New(nil, ""), Log: slog.New(slog.DiscardHandler), DataDir: dir, Exe: exe})
	if err != nil {
		t.Fatal(err)
	}
	limited, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	defer m.Shutdown(limited)
	name, tpl := "Mundo", "testgame"
	v, err := m.Create(ctx, instance.Input{Name: &name, Template: &tpl, Variables: map[string]any{"bots": 0}})
	if err != nil {
		t.Fatal(err)
	}
	i, _ := m.Get(v.ID)
	for i.View().Install.Status != instance.InstallReady {
		time.Sleep(5 * time.Millisecond)
	}
	live := Live{Manager: m, Cycle: cycle{m}}
	if err := live.Start(limited, v.ID); err != nil {
		t.Fatal(err)
	}
	if n := live.Players(ctx, v.ID); n != 0 {
		t.Errorf("%d jugadores", n)
	}
	if err := m.Command(v.ID, "join ana"); err != nil {
		t.Fatal(err)
	}
	for live.Players(ctx, v.ID) != 1 {
		time.Sleep(5 * time.Millisecond)
	}
	first := i.View().StartedAt
	s := New(Config{Servers: live, Log: slog.New(slog.DiscardHandler)})
	defer s.Shutdown()
	if err := s.Do(limited, v.ID, "ana", Options{Seconds: 5}); err != nil {
		t.Fatal(err)
	}
	events, sub := i.Subscribe(500)
	sub.Cancel()
	var said []string
	for _, e := range events {
		if e.Type == console.EventLine && e.Level == console.LevelChat {
			said = append(said, e.Text)
		}
	}
	if len(said) != 5 || !strings.HasSuffix(said[0], "El servidor se reinicia en 5 segundos") || !strings.HasSuffix(said[4], "en 1 segundo") {
		t.Errorf("%q", said)
	}
	if again := i.View().StartedAt; again == nil || !again.After(*first) {
		t.Error("no se reinició")
	}
	for what, err := range map[string]error{"State": second(live.State("x")), "Announce": live.Announce("x", "hola")} {
		if !fault.Is(err, fault.KindNotFound) {
			t.Errorf("%s: %v", what, err)
		}
	}
	if live.Players(ctx, "x") != 0 {
		t.Error("instancia inexistente")
	}
}

func second[T any](_ T, err error) error { return err }
