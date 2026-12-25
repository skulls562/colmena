package staging

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/isolate"
	"github.com/skulls562/colmena/internal/mc/content"
	"github.com/skulls562/colmena/internal/mc/mctest/lab"
	"github.com/skulls562/colmena/internal/mc/server"
	"github.com/skulls562/colmena/internal/mc/updates"
)

func TestMain(m *testing.M) {
	isolate.MaybeRunHelper()
	lab.MaybeRunGame()
	os.Exit(m.Run())
}

type bench struct {
	*lab.Lab
	s    *Service
	inst *instance.Instance
	t    *testing.T
}

func setup(t *testing.T) *bench {
	t.Helper()
	l := lab.New(t)
	l.Paper("26.3", 100)
	engine := updates.New(updates.Options{
		Store: l.Store, Manager: l.Manager, Backups: l.Backups, Tasks: l.Tasks, Content: l.Library.Content, Releases: l.Minecraft.Releases, Modpacks: l.Library.Modpacks,
		Incidents: l.Doctor.Incidents, Audit: l.Audit, Log: l.Log, Settle: 200 * time.Millisecond, Ready: 30 * time.Second,
	})
	s := New(Options{Store: l.Store, Manager: l.Manager, Backups: l.Backups, Tasks: l.Tasks, Content: l.Library.Content, Updates: engine, Audit: l.Audit, Log: l.Log})
	return &bench{l, s, l.Server("paper", "26.3"), t}
}

func (b *bench) must(err error) {
	b.t.Helper()
	if err != nil {
		b.t.Fatal(err)
	}
}

func (b *bench) install(i *instance.Instance, id string) {
	b.t.Helper()
	_, err := b.Library.Content.Install(b.Ctx, content.Place{Dir: i.Dir(), User: "ana"}, content.Install{Source: "modrinth", ID: id}, nil)
	b.must(err)
}

func (b *bench) copy(in Input) (Copy, *instance.Instance) {
	b.t.Helper()
	in.User = "ana"
	c, t, err := b.s.Create(b.Ctx, b.inst, in)
	b.must(err)
	if c.State != Creating || t.Ref != c.ID {
		b.t.Errorf("%+v %+v", c, t)
	}
	b.must(b.Wait(b.inst.ID(), t))
	list, err := b.s.List(b.Ctx, b.inst.ID())
	b.must(err)
	i := slices.IndexFunc(list, func(x Copy) bool { return x.ID == c.ID })
	inst, err := b.Manager.Get(c.ID)
	b.must(err)
	b.Until("vigilada", func() bool { return b.Doctor.Watching(c.ID) })
	return list[i], inst
}

func (b *bench) promote(id string, in Promotion, accept ...string) (updates.Update, error) {
	b.t.Helper()
	plan, err := b.s.Plan(b.Ctx, b.inst, id, in)
	if err != nil {
		return updates.Update{}, err
	}
	u, t, err := b.s.Updates.Run(b.Ctx, b.inst, plan, updates.RunOptions{User: "ana", Accept: accept})
	if err != nil {
		return u, err
	}
	err = b.Wait(b.inst.ID(), t)
	got, gerr := b.s.Updates.Get(b.Ctx, b.inst.ID(), u.ID)
	b.must(gerr)
	return got, err
}

func (b *bench) stop(i *instance.Instance) {
	b.t.Helper()
	b.must(i.Drain(b.Ctx))
}

func risks(p *updates.Plan) string {
	var out []string
	for _, r := range p.Risks {
		out = append(out, r.ID)
	}
	return strings.Join(out, " ")
}

func TestCopyIsCompleteAndQuiet(t *testing.T) {
	b := setup(t)
	b.Publish(lab.Release{ID: "DiscordSRV", Version: "1.0"})
	b.install(b.inst, "DiscordSRV")
	b.Write(b.inst, "ops.json", "[]")
	b.must(b.Manager.SetGate(b.Ctx, b.inst.ID(), false))
	b.Write(b.inst, "server.properties", b.Read(b.inst, "server.properties")+"enable-rcon=true\nrcon.port=25575\n")
	b.Start(b.inst)
	b.Write(b.inst, "world/partida.txt", "mundo")
	c, inst := b.copy(Input{})
	if c.State != Ready || c.Name != "Supervivencia (pruebas)" || c.Network || c.MCVersion != "26.3" || c.Build != "100" || c.Online || c.Port == 0 || len(c.Warnings) != 1 || !strings.Contains(c.Warnings[0], "Discord") {
		t.Errorf("%+v", c)
	}
	if !b.inst.Online() {
		t.Error("la original sigue encendida")
	}
	v := inst.View()
	if b.Jars(inst) != "DiscordSRV-1.0.jar" || b.Read(inst, "world/partida.txt") != "mundo" || b.Read(inst, "ops.json") != "[]" || v.Autostart || v.Restart.Enabled || inst.Gate().On || !slices.Equal(v.Tags, []string{"pruebas"}) {
		t.Errorf("%s %+v", b.Jars(inst), v)
	}
	props := b.Read(inst, "server.properties")
	if !strings.Contains(props, "server-ip=127.0.0.1") || !strings.Contains(props, "enable-rcon=false") {
		t.Errorf("%s", props)
	}
	if list, _ := b.Backups.List(b.Ctx, b.inst.ID()); len(list) != 0 {
		t.Errorf("la copia de paso se borra: %+v", list)
	}
	// Las dos a la vez, cada una en su puerto y con su mundo.
	b.Start(inst)
	b.Write(inst, "world/partida.txt", "de la copia")
	if b.Read(b.inst, "world/partida.txt") != "mundo" || !b.inst.Online() || b.inst.View().Ports[0].Port == v.Ports[0].Port {
		t.Error("no pueden pisarse")
	}
	if now := b.Read(inst, "server.properties"); !strings.Contains(now, "server-ip=127.0.0.1") || strings.Contains(now, "server-port="+b.port()) {
		t.Errorf("al encender sigue callada: %s", now)
	}

	if from, err := b.s.SourceOf(b.Ctx, c.ID); err != nil || from != b.inst.ID() {
		t.Error(from, err)
	}
	if _, _, err := b.s.Create(b.Ctx, inst, Input{}); !fault.Is(err, fault.KindConflict) {
		t.Errorf("copia de copia no: %v", err)
	}
	open, second := b.copy(Input{Name: "Otra", Network: true})
	if open.Name != "Otra" || !open.Network || !strings.Contains(b.Read(second, "server.properties"), "server-ip=\n") {
		t.Errorf("%+v %s", open, b.Read(second, "server.properties"))
	}
	if _, _, err := b.s.Create(b.Ctx, b.inst, Input{}); !fault.Is(err, fault.KindConflict) || !strings.Contains(err.Error(), "2 copias") {
		t.Error(err)
	}

	// Descartar la apaga y no deja nada.
	dir := inst.Dir()
	if _, err := b.s.Discard(b.Ctx, "nada", c.ID); !fault.Is(err, fault.KindNotFound) {
		t.Errorf("de otra instancia no: %v", err)
	}
	if name, err := b.s.Discard(b.Ctx, b.inst.ID(), c.ID); err != nil || name != c.Name {
		t.Fatal(name, err)
	}
	left, _ := filepath.Glob(filepath.Join(b.Dir, "trash", "*"))
	if _, err := os.Stat(dir); err == nil || len(left) != 0 {
		t.Errorf("queda %v", left)
	}
	if list, _ := b.s.List(b.Ctx, b.inst.ID()); len(list) != 1 {
		t.Errorf("%+v", list)
	}
}

func (b *bench) port() string {
	for line := range strings.Lines(b.Read(b.inst, "server.properties")) {
		if p, ok := strings.CutPrefix(line, "server-port="); ok {
			return p
		}
	}
	return "?"
}

func TestPromoteWhatWorked(t *testing.T) {
	b := setup(t)
	b.Paper("26.4", 7)
	both := []string{"26.3", "26.4"}
	b.Publish(lab.Release{ID: "Uno", Version: "1.0", MC: both})
	b.Publish(lab.Release{ID: "Fuera", Version: "1.0", MC: both})
	b.install(b.inst, "Uno")
	b.install(b.inst, "Fuera")
	b.Start(b.inst)
	b.stop(b.inst)
	b.Write(b.inst, "world/partida.txt", "antes de copiar")
	c, inst := b.copy(Input{})
	if _, err := b.promote(c.ID, Promotion{}, "never_started"); err == nil || !strings.Contains(err.Error(), "ya está al día") {
		t.Errorf("sin cambios no hay nada que pasar: %v", err)
	}

	// En la copia: versión nueva de Minecraft, un plugin actualizado, uno nuevo y otro quitado.
	b.Publish(lab.Release{ID: "Uno", Version: "2.0", MC: both})
	b.Publish(lab.Release{ID: "Nuevo", Version: "1.0", MC: both})
	engine := b.s.Updates
	plan, err := engine.Plan(b.Ctx, inst, updates.Request{Kind: updates.Server, MCVersion: "26.4"})
	b.must(err)
	_, tk, err := engine.Run(b.Ctx, inst, plan, updates.RunOptions{User: "ana", Accept: []string{"world_upgrade"}})
	b.must(err)
	b.must(b.Wait(inst.ID(), tk))
	b.install(inst, "Nuevo")
	_, err = b.Library.Content.Remove(b.Ctx, content.Place{Dir: inst.Dir()}, "", "Fuera", false)
	b.must(err)
	// Mientras, en la original se sigue jugando.
	b.Write(b.inst, "world/partida.txt", "lo jugado después")

	b.Start(inst)
	if _, err := b.promote(c.ID, Promotion{}); !fault.Is(err, fault.KindConflict) || !strings.Contains(err.Error(), "apaga") {
		t.Errorf("encendida no: %v", err)
	}
	b.stop(inst)
	b.Write(inst, "logs/latest.log", "x")
	plan, err = b.s.Plan(b.Ctx, b.inst, c.ID, Promotion{})
	b.must(err)
	if risks(plan) != "world_upgrade" || len(plan.Changes) != 4 || plan.Changes[0].To != "26.4 (7)" {
		t.Fatalf("%+v", plan.Preview)
	}
	u, err := b.promote(c.ID, Promotion{}, "world_upgrade")
	if err != nil || u.Status != updates.Done || u.Kind != updates.Promote || b.Jars(b.inst) != "Nuevo-1.0.jar Uno-2.0.jar" || b.Read(b.inst, "world/partida.txt") != "lo jugado después" {
		t.Fatalf("%+v %v %s %q", u, err, b.Jars(b.inst), b.Read(b.inst, "world/partida.txt"))
	}
	now, _ := server.Installation(b.inst.Dir())
	if now.MCVersion != "26.4" || b.inst.View().Variables["mc_version"] != "26.4" || strings.Contains(b.Read(b.inst, "server.properties"), "server-ip=127.0.0.1") {
		t.Errorf("%+v", now)
	}
	list, _ := b.s.List(b.Ctx, b.inst.ID())
	if len(list) != 1 || list[0].Promoted == nil {
		t.Errorf("%+v", list)
	}
	tk, err = engine.Revert(b.Ctx, b.inst, u.ID, "ana")
	b.must(err)
	b.must(b.Wait(b.inst.ID(), tk))
	if now, _ := server.Installation(b.inst.Dir()); now.MCVersion != "26.3" || b.Jars(b.inst) != "Fuera-1.0.jar Uno-1.0.jar" || b.Read(b.inst, "world/partida.txt") != "lo jugado después" {
		t.Errorf("%+v %s", now, b.Jars(b.inst))
	}
}

func TestPromoteTheWorldOnlyIfAsked(t *testing.T) {
	b := setup(t)
	b.Start(b.inst)
	b.stop(b.inst)
	b.Write(b.inst, "world_nether/viejo.txt", "x")
	c, inst := b.copy(Input{})
	b.Write(inst, "world/obra.txt", "construido en la copia")
	b.must(os.RemoveAll(filepath.Join(inst.Dir(), "world_nether")))
	plan, err := b.s.Plan(b.Ctx, b.inst, c.ID, Promotion{World: true})
	b.must(err)
	if risks(plan) != "never_started world_replaced" {
		t.Errorf("%s", risks(plan))
	}
	if _, err := b.promote(c.ID, Promotion{World: true}, "never_started"); err == nil {
		t.Error("hay que aceptar que se pierde el mundo")
	}
	if u, err := b.promote(c.ID, Promotion{World: true}, "never_started", "world_replaced"); err != nil || u.Status != updates.Done {
		t.Fatalf("%+v %v", u, err)
	}
	if b.Read(b.inst, "world/obra.txt") == "" || b.Read(b.inst, "world_nether/viejo.txt") != "" {
		t.Error("el mundo entero es el de la copia")
	}
	if b.Read(inst, "world/obra.txt") == "" {
		t.Error("la copia conserva el suyo")
	}
	// Un nombre de mundo tramposo no saca a nadie de su carpeta.
	for _, name := range []string{"../fuera", ".colmena", "a/b", "plugins"} {
		b.must(os.MkdirAll(filepath.Join(inst.Dir(), "plugins"), 0o755))
		b.Write(inst, "server.properties", "level-name="+name+"\n")
		if err := moveWorld(b.Ctx, inst.Dir(), b.inst.Dir(), nil); !fault.Is(err, fault.KindConflict) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if b.Read(b.inst, "world/obra.txt") == "" {
		t.Error("no se tocó nada")
	}
}

func TestPromoteRejects(t *testing.T) {
	b := setup(t)
	if _, err := b.s.Plan(b.Ctx, b.inst, "nada", Promotion{}); !fault.Is(err, fault.KindNotFound) {
		t.Error(err)
	}
	c, inst := b.copy(Input{})
	lock := b.Read(b.inst, server.LockFile)
	b.Write(b.inst, server.LockFile, strings.Replace(lock, `"mc_version": "26.3"`, `"mc_version": "26.4"`, 1))
	if _, err := b.s.Plan(b.Ctx, b.inst, c.ID, Promotion{}); err == nil || !strings.Contains(err.Error(), "copia nueva") {
		t.Errorf("la original avanzó: %v", err)
	}
	b.Write(b.inst, server.LockFile, strings.Replace(lock, `"paper"`, `"purpur"`, 1))
	if _, err := b.s.Plan(b.Ctx, b.inst, c.ID, Promotion{}); err == nil || !strings.Contains(err.Error(), "otro software") {
		t.Error(err)
	}
	b.Write(b.inst, server.LockFile, lock)
	inst.SetInstalled("rota")
	if _, err := b.s.Plan(b.Ctx, b.inst, c.ID, Promotion{}); err == nil {
		t.Error("la copia está rota")
	}
}

func TestFailedOrCutCopiesLeaveNothing(t *testing.T) {
	b := setup(t)
	set, err := b.Backups.Settings(b.Ctx, b.inst.ID())
	b.must(err)
	set.MinFreeMB = 10 << 20
	_, err = b.Backups.SetSettings(b.Ctx, b.inst.ID(), set)
	b.must(err)
	c, tk, err := b.s.Create(b.Ctx, b.inst, Input{User: "ana"})
	b.must(err)
	if err := b.Wait(b.inst.ID(), tk); !fault.Is(err, fault.KindNoSpace) {
		t.Fatal(err)
	}
	if _, err := b.Manager.Get(c.ID); err == nil {
		t.Error("no debe quedar la instancia")
	}
	if !b.Audited("minecraft.staging.create", "ok=false") {
		t.Error("falta en la auditoría")
	}
	set.MinFreeMB = 0
	_, err = b.Backups.SetSettings(b.Ctx, b.inst.ID(), set)
	b.must(err)
	c, inst := b.copy(Input{})
	b.must(b.s.save(context.Background(), note{id: c.ID, Source: b.inst.ID(), CreatedAt: time.Now()})) // como si no hubiera acabado
	b.s.Recover(b.Ctx)
	if _, err := os.Stat(inst.Dir()); err == nil {
		t.Error("al volver a abrir se borra lo que quedó a medias")
	}
	if _, _, err := b.s.Create(b.Ctx, b.inst, Input{Port: b.inst.View().Ports[0].Port}); !fault.Is(err, fault.KindConflict) {
		t.Errorf("ese puerto es de la original: %v", err)
	}
	b.inst.SetInstalled("rota")
	if _, _, err := b.s.Create(b.Ctx, b.inst, Input{}); !fault.Is(err, fault.KindConflict) {
		t.Error(err)
	}
}

func TestDiscardRejectsCreatingCopy(t *testing.T) {
	b := setup(t)
	name := "En creacion"
	inst, done, err := b.Manager.Duplicate(b.Ctx, b.inst.ID(), instance.Input{Name: &name, Tags: &[]string{tag}})
	b.must(err)
	n := note{id: inst.ID(), Source: b.inst.ID(), Warnings: []string{}, User: "ana", CreatedAt: time.Now().UTC().Truncate(time.Millisecond)}
	b.must(b.s.save(b.Ctx, n))

	if got := view(inst, n); got.State != Creating {
		t.Fatalf("esperaba estado creating, vino %+v", got)
	}
	if _, err := b.s.Discard(b.Ctx, b.inst.ID(), inst.ID()); !fault.Is(err, fault.KindConflict) || !strings.Contains(err.Error(), "todavía se está creando") {
		t.Fatalf("descartar una copia en creación debía fallar con 409 claro: %v", err)
	}
	if _, err := b.Manager.Get(inst.ID()); err != nil {
		t.Fatalf("la copia en creación no debía borrarse: %v", err)
	}

	// Si la creación falló, sí se puede descartar para limpiar.
	done(errors.New("fallo de prueba"))
	if got := view(inst, n); got.State != Failed {
		t.Fatalf("esperaba estado failed, vino %+v", got)
	}
	if gotName, err := b.s.Discard(b.Ctx, b.inst.ID(), inst.ID()); err != nil || gotName != name {
		t.Fatalf("descartar una copia fallida debía funcionar: %q %v", gotName, err)
	}
	if _, err := b.Manager.Get(inst.ID()); err == nil {
		t.Fatal("la copia fallida debía quedar borrada")
	}
}
