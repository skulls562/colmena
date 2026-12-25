package updates

import (
	"errors"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/backup"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/isolate"
	"github.com/skulls562/colmena/internal/mc/content"
	"github.com/skulls562/colmena/internal/mc/mctest/lab"
	"github.com/skulls562/colmena/internal/mc/server"
	"github.com/skulls562/colmena/internal/task"
)

func TestMain(m *testing.M) {
	isolate.MaybeRunHelper()
	lab.MaybeRunGame()
	os.Exit(m.Run())
}

type bench struct {
	*lab.Lab
	*Engine
	inst *instance.Instance
	t    *testing.T
}

func newEngine(l *lab.Lab) *Engine {
	return New(Options{
		Store: l.Store, Manager: l.Manager, Backups: l.Backups, Tasks: l.Tasks, Content: l.Library.Content, Releases: l.Minecraft.Releases, Modpacks: l.Library.Modpacks,
		Incidents: l.Doctor.Incidents, Audit: l.Audit, Log: l.Log, Settle: 400 * time.Millisecond, Ready: 30 * time.Second,
	})
}

func setup(t *testing.T) *bench {
	t.Helper()
	l := lab.New(t)
	l.Paper("26.3", 100)
	return &bench{l, newEngine(l), l.Server("paper", "26.3"), t}
}

func (b *bench) install(id string) {
	b.t.Helper()
	if _, err := b.Content.Install(b.Ctx, content.Place{Dir: b.inst.Dir(), User: "ana"}, content.Install{Source: "modrinth", ID: id}, nil); err != nil {
		b.t.Fatal(err)
	}
}

func (b *bench) preview(r Request) Preview {
	b.t.Helper()
	p, err := b.Preview(b.Ctx, b.inst, r)
	if err != nil {
		b.t.Fatal(err)
	}
	return p
}

// do hace un cambio y espera a que termine.
func (b *bench) do(r Request, o RunOptions) (Update, error) {
	b.t.Helper()
	plan, err := b.Plan(b.Ctx, b.inst, r)
	if err != nil {
		b.t.Fatal(err)
	}
	o.User = "ana"
	u, t, err := b.Run(b.Ctx, b.inst, plan, o)
	if err != nil {
		return u, err
	}
	err = b.Wait(b.inst.ID(), t)
	got, gerr := b.Get(b.Ctx, b.inst.ID(), u.ID)
	if gerr != nil {
		b.t.Fatal(gerr)
	}
	return got, err
}

func (b *bench) undo(id string) (Update, error) {
	b.t.Helper()
	t, err := b.Revert(b.Ctx, b.inst, id, "ana")
	if err != nil {
		return Update{}, err
	}
	err = b.Wait(b.inst.ID(), t)
	got, gerr := b.Get(b.Ctx, b.inst.ID(), id)
	if gerr != nil {
		b.t.Fatal(gerr)
	}
	return got, err
}

func (b *bench) version() string {
	b.t.Helper()
	now, err := server.Installation(b.inst.Dir())
	if err != nil {
		b.t.Fatal(err)
	}
	return now.MCVersion + "/" + now.Build
}

func risks(p Preview) string {
	var out []string
	for _, r := range p.Risks {
		out = append(out, r.ID+":"+string(r.Level))
	}
	return strings.Join(out, " ")
}

func TestPluginUpdateIsCopiedCheckedAndRevertible(t *testing.T) {
	b := setup(t)
	b.Publish(lab.Release{ID: "Uno", Version: "1.0"})
	b.Publish(lab.Release{ID: "Dos", Version: "1.0"})
	b.install("Uno")
	b.install("Dos")
	if p := b.preview(Request{Kind: Content}); len(p.Changes) != 0 || p.Blocked {
		t.Errorf("no hay nada nuevo: %+v", p)
	}
	if _, err := b.do(Request{Kind: Content}, RunOptions{}); !fault.Is(err, fault.KindConflict) {
		t.Errorf("sin cambios no se hace nada: %v", err)
	}
	b.Publish(lab.Release{ID: "Tres", Version: "1.0"})
	b.Publish(lab.Release{ID: "Uno", Version: "2.0", Needs: []string{"Tres"}})
	b.Start(b.inst)
	b.Write(b.inst, "world/partida.txt", "antes")
	p := b.preview(Request{Kind: Content})
	if len(p.Changes) != 2 || p.Changes[0] != (Change{ActionUpdate, "Uno", "1.0", "2.0", ""}) || p.Changes[1].Name != "Tres" || risks(p) != "restart:info" || p.Title != "Actualizar Uno a 2.0" {
		t.Errorf("%+v", p)
	}
	if b.Jars(b.inst) != "Dos-1.0.jar Uno-1.0.jar" {
		t.Error("mirar no cambia nada")
	}
	u, err := b.do(Request{Kind: Content}, RunOptions{})
	if err != nil || u.Status != Done || !u.Check.OK || !u.Check.Ready || len(u.Check.Incidents) != 0 || !u.Changed || !u.Revertible || !strings.Contains(u.RevertNote, "se pierde lo que se haya jugado") || u.Phase != PhaseEnd || u.FinishedAt == nil {
		t.Fatalf("%+v %v", u, err)
	}
	if b.Jars(b.inst) != "Dos-1.0.jar Tres-1.0.jar Uno-2.0.jar" || !b.inst.Online() {
		t.Errorf("%s, encendido %v", b.Jars(b.inst), b.inst.Online())
	}
	copies, _ := b.Backups.List(b.Ctx, b.inst.ID())
	if len(copies) != 1 || copies[0].ID != u.BackupID || copies[0].Reason != backup.ReasonPreUpdate || copies[0].Hot || copies[0].Name != "Antes de: Actualizar Uno a 2.0" {
		t.Errorf("%+v", copies)
	}

	// Un clic y todo vuelve: plugins, mundo y encendido.
	b.Write(b.inst, "world/partida.txt", "después")
	u, err = b.undo(u.ID)
	if err != nil || u.Status != Reverted || u.RevertedBy != "ana" || u.RevertCheck == nil || !u.RevertCheck.OK || u.Revertible {
		t.Fatalf("%+v %v", u, err)
	}
	if b.Jars(b.inst) != "Dos-1.0.jar Uno-1.0.jar" || b.Read(b.inst, "world/partida.txt") != "antes" || !b.inst.Online() {
		t.Errorf("%s %q", b.Jars(b.inst), b.Read(b.inst, "world/partida.txt"))
	}
	_, undo, _, err := b.Content.List(b.Ctx, b.inst.Dir(), false)
	if err != nil || undo == nil || undo.Action != "install" {
		t.Errorf("el historial de plugins también vuelve: %+v %v", undo, err)
	}
	if _, err := b.undo(u.ID); !fault.Is(err, fault.KindConflict) {
		t.Errorf("dos veces no: %v", err)
	}
	if _, err := b.undo("nada"); !fault.Is(err, fault.KindNotFound) {
		t.Error(err)
	}
	if !b.Audited("ana", "minecraft.update ", "ok=true") || !b.Audited("ana", "minecraft.update.revert", "ok=true") {
		t.Error("falta en la auditoría")
	}
}

func TestBrokenPluginStopsTheServerAndOffersToRevert(t *testing.T) {
	b := setup(t)
	b.Publish(lab.Release{ID: "Uno", Version: "1.0"})
	b.install("Uno")
	b.Publish(lab.Release{ID: "Uno", Version: "2.0", Mark: lab.Breaks})
	b.Start(b.inst)
	u, err := b.do(Request{Kind: Content}, RunOptions{})
	if !fault.Is(err, fault.KindConflict) || u.Status != Failed || u.Check.OK || !u.Check.Ready || len(u.Check.Incidents) != 1 || u.Check.Incidents[0].Rule != "plugin_load" || !u.Revertible || !strings.Contains(u.Error, "No se pudo cargar") {
		t.Fatalf("%+v %v", u, err)
	}
	if b.inst.Online() || b.Jars(b.inst) != "Uno-2.0.jar" {
		t.Error("se deja apagado y sin tocar hasta que la persona decida")
	}
	if u, err = b.undo(u.ID); err != nil || u.Status != Reverted || b.Jars(b.inst) != "Uno-1.0.jar" || !b.inst.Online() {
		t.Fatalf("%+v %v", u, err)
	}
	// Repetirlo vuelve a fallar: el aviso de la vez anterior no lo tapa.
	u, err = b.do(Request{Kind: Content}, RunOptions{AutoRevert: true})
	if err == nil || u.Status != Reverted || u.RevertedBy != systemUser || u.RevertCheck == nil || !u.RevertCheck.OK || !strings.Contains(u.Error, "Se volvió a la copia") {
		t.Fatalf("%+v %v", u, err)
	}
	if b.Jars(b.inst) != "Uno-1.0.jar" || !b.inst.Online() {
		t.Errorf("%s %v", b.Jars(b.inst), b.inst.Online())
	}
}

func TestServerThatDiesIsReverted(t *testing.T) {
	for mark, want := range map[string]string{lab.Kills: "antes de terminar de arrancar", lab.Fades: "se cerró enseguida"} {
		b := setup(t)
		b.Publish(lab.Release{ID: "Uno", Version: "1.0"})
		b.install("Uno")
		b.Publish(lab.Release{ID: "Uno", Version: "2.0", Mark: mark})
		u, err := b.do(Request{Kind: Content, IDs: []string{"Uno"}}, RunOptions{AutoRevert: true})
		if err == nil || u.Status != Reverted || !strings.Contains(u.Check.Error, want) || b.Jars(b.inst) != "Uno-1.0.jar" {
			t.Errorf("%s: %+v %v", mark, u, err)
		}
		if b.inst.Online() || b.inst.View().Install.Status != instance.InstallReady {
			t.Error("estaba apagado y así se queda, listo para encender")
		}
	}
}

func TestOldIncidentsAreNotTheUpdatesFault(t *testing.T) {
	b := setup(t)
	b.Publish(lab.Release{ID: "Roto", Version: "1.0", Mark: lab.Breaks})
	b.Publish(lab.Release{ID: "Uno", Version: "1.0"})
	b.install("Roto")
	b.install("Uno")
	b.Start(b.inst)
	b.Until("el aviso de antes", func() bool { return len(b.Doctor.Incidents(b.inst.ID())) == 1 })
	b.Publish(lab.Release{ID: "Uno", Version: "2.0"})
	u, err := b.do(Request{Kind: Content}, RunOptions{})
	if err != nil || u.Status != Done || !u.Check.OK {
		t.Fatalf("%+v %v", u, err)
	}
}

func TestMinecraftUpgrade(t *testing.T) {
	b := setup(t)
	b.Paper("26.4", 7)
	b.Paper("26.2", 9)
	b.Publish(lab.Release{ID: "Sube", Version: "1.0"})
	b.Publish(lab.Release{ID: "Vale", Version: "1.0", MC: []string{"26.3", "26.4"}})
	b.Publish(lab.Release{ID: "Queda", Version: "1.0"})
	for _, id := range []string{"Sube", "Vale", "Queda"} {
		b.install(id)
	}
	b.Publish(lab.Release{ID: "Sube", Version: "2.0", MC: []string{"26.4"}})
	b.Start(b.inst) // crea el mundo
	if _, err := b.Manager.Stop(b.inst.ID()); err != nil {
		t.Fatal(err)
	}
	b.Until("apagado", func() bool { return !b.inst.Online() })

	if p := b.preview(Request{Kind: Server}); len(p.Changes) != 0 || len(p.Notes) != 1 {
		t.Errorf("ya está al día: %+v", p)
	}
	down := b.preview(Request{Kind: Server, MCVersion: "26.2"})
	if !down.Blocked || risks(down) != "world_downgrade:blocked" {
		t.Errorf("%+v", down)
	}
	if _, err := b.do(Request{Kind: Server, MCVersion: "26.2"}, RunOptions{Accept: []string{"world_downgrade"}}); !fault.Is(err, fault.KindConflict) || b.version() != "26.3/100" {
		t.Errorf("bajar con mundo no se puede ni aceptándolo: %v", err)
	}
	up := b.preview(Request{Kind: Server, MCVersion: "26.4"})
	if risks(up) != "world_upgrade:confirm content_without_version:confirm" || len(up.Changes) != 2 || up.Changes[0].To != "26.4 (7)" || up.Changes[1].Name != "Sube" || up.Risks[1].Items[0] != "Queda 1.0" {
		t.Errorf("%+v", up)
	}
	var missing *NotAccepted
	if _, err := b.do(Request{Kind: Server, MCVersion: "26.4"}, RunOptions{Accept: []string{"world_upgrade"}}); !errors.As(err, &missing) || len(missing.Risks) != 1 || !strings.Contains(err.Error(), "no tiene versión nueva") {
		t.Errorf("%v", err)
	}
	if list, _ := b.List(b.Ctx, b.inst.ID()); len(list) != 0 {
		t.Errorf("lo rechazado no queda en el historial: %+v", list)
	}
	remove := Request{Kind: Server, MCVersion: "26.4", RemoveStuck: true}
	if p := b.preview(remove); risks(p) != "world_upgrade:confirm content_removed:confirm" || p.Changes[2].Action != ActionRemove {
		t.Errorf("%+v", p)
	}
	u, err := b.do(remove, RunOptions{Accept: []string{"world_upgrade", "content_removed"}})
	if err != nil || u.Status != Done || b.version() != "26.4/7" || b.Jars(b.inst) != "Sube-2.0.jar Vale-1.0.jar" || len(u.Changes) != 3 {
		t.Fatalf("%+v %v %s %s", u, err, b.version(), b.Jars(b.inst))
	}
	if b.inst.Online() || b.inst.View().Variables["mc_version"] != "26.4" {
		t.Errorf("%+v", b.inst.View())
	}
	if u, err = b.undo(u.ID); err != nil || b.version() != "26.3/100" || b.Jars(b.inst) != "Queda-1.0.jar Sube-1.0.jar Vale-1.0.jar" || b.inst.View().Variables["mc_version"] != "26.3" || b.inst.Online() {
		t.Fatalf("%+v %v %s %s", u, err, b.version(), b.Jars(b.inst))
	}
}

func TestHalfDoneUpgradeAlwaysGoesBack(t *testing.T) {
	b := setup(t)
	b.Paper("26.4", 7)
	b.Publish(lab.Release{ID: "Uno", Version: "1.0"})
	b.install("Uno")
	plan, err := b.Plan(b.Ctx, b.inst, Request{Kind: Server, MCVersion: "26.4"})
	if err != nil {
		t.Fatal(err)
	}
	b.MC.Set("https://fill-data.papermc.io/v1/objects/26.4-7/paper.jar", []byte("otra cosa"))
	u, tk, err := b.Run(b.Ctx, b.inst, plan, RunOptions{User: "ana", Accept: []string{"content_without_version"}}) // sin pedir que vuelva sola
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Wait(b.inst.ID(), tk); err == nil {
		t.Fatal("la descarga no coincide con su huella")
	}
	u, err = b.Get(b.Ctx, b.inst.ID(), u.ID)
	if err != nil || u.Status != Reverted || u.Check != nil || b.version() != "26.3/100" || b.inst.View().Install.Status != instance.InstallReady || b.inst.View().Variables["mc_version"] != "26.3" {
		t.Fatalf("%+v %v %s %+v", u, err, b.version(), b.inst.View().Install)
	}
	b.Start(b.inst)
}

func TestPlayersOnlineMustBeAccepted(t *testing.T) {
	b := setup(t)
	b.Publish(lab.Release{ID: "Uno", Version: "1.0"})
	b.install("Uno")
	b.Publish(lab.Release{ID: "Uno", Version: "2.0"})
	b.Start(b.inst)
	if err := b.Manager.Command(b.inst.ID(), "entra ana"); err != nil {
		t.Fatal(err)
	}
	b.Until("ana dentro", func() bool { return len(b.inst.View().Players) == 1 })
	p := b.preview(Request{Kind: Content})
	if risks(p) != "players_online:confirm" || !slices.Equal(p.Risks[0].Items, []string{"ana"}) {
		t.Errorf("%+v", p)
	}
	var missing *NotAccepted
	if _, err := b.do(Request{Kind: Content}, RunOptions{}); !errors.As(err, &missing) {
		t.Error(err)
	}
	if !b.inst.Online() {
		t.Error("ni se apagó")
	}
}

func TestOnlyOneChangeAtATimeAndOnlyTheLastIsRevertible(t *testing.T) {
	b := setup(t)
	b.Publish(lab.Release{ID: "Uno", Version: "1.0"})
	b.install("Uno")
	var ids []string
	for _, v := range []string{"2.0", "3.0"} {
		b.Publish(lab.Release{ID: "Uno", Version: v})
		u, err := b.do(Request{Kind: Content}, RunOptions{})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, u.ID)
	}
	if _, err := b.undo(ids[0]); !fault.Is(err, fault.KindConflict) || !strings.Contains(err.Error(), "posteriores") {
		t.Error(err)
	}
	if _, err := b.undo(ids[1]); err != nil {
		t.Fatal(err)
	}
	if _, err := b.undo(ids[0]); err != nil || b.Jars(b.inst) != "Uno-1.0.jar" {
		t.Errorf("deshecho el último, se puede el anterior: %v %s", err, b.Jars(b.inst))
	}
	release, err := b.inst.Seize("otra cosa")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.do(Request{Kind: Content}, RunOptions{}); !fault.Is(err, fault.KindConflict) {
		t.Errorf("reservada: %v", err)
	}
	release()
	u, _ := b.Get(b.Ctx, b.inst.ID(), ids[1])
	if err := b.Backups.Forget(b.Ctx, b.inst.ID()); err != nil {
		t.Fatal(err)
	}
	u.Status, u.instance = Done, b.inst.ID()
	if err := b.save(b.Ctx, u); err != nil {
		t.Fatal(err)
	}
	if _, err := b.undo(ids[1]); err == nil || !strings.Contains(err.Error(), "ya no está") {
		t.Errorf("sin copia no: %v", err)
	}
}

func TestFailedCopyChangesNothing(t *testing.T) {
	b := setup(t)
	b.Publish(lab.Release{ID: "Uno", Version: "1.0"})
	b.install("Uno")
	b.Publish(lab.Release{ID: "Uno", Version: "2.0"})
	set, err := b.Backups.Settings(b.Ctx, b.inst.ID())
	if err != nil {
		t.Fatal(err)
	}
	set.MinFreeMB = 10 << 20 // más disco del que hay
	if _, err := b.Backups.SetSettings(b.Ctx, b.inst.ID(), set); err != nil {
		t.Fatal(err)
	}
	b.Start(b.inst)
	u, err := b.do(Request{Kind: Content}, RunOptions{AutoRevert: true})
	if !fault.Is(err, fault.KindNoSpace) || u.Status != Failed || u.Changed || u.Revertible || b.Jars(b.inst) != "Uno-1.0.jar" {
		t.Fatalf("%+v %v", u, err)
	}
	b.Until("encendido como estaba", func() bool { return b.inst.View().State == instance.StateRunning })
}

func TestCancelGoesBackOrLeavesItRevertible(t *testing.T) {
	b := setup(t)
	b.Publish(lab.Release{ID: "Uno", Version: "1.0"})
	b.install("Uno")
	b.Publish(lab.Release{ID: "Uno", Version: "2.0"})
	b.Settle = time.Minute
	plan, err := b.Plan(b.Ctx, b.inst, Request{Kind: Content})
	if err != nil {
		t.Fatal(err)
	}
	u, tk, err := b.Run(b.Ctx, b.inst, plan, RunOptions{User: "ana"})
	if err != nil {
		t.Fatal(err)
	}
	b.Until("comprobando", func() bool {
		got, err := b.Get(b.Ctx, b.inst.ID(), u.ID)
		return err == nil && got.Phase == PhaseCheck && got.Task == tk.ID && !got.Revertible && b.inst.View().State == instance.StateRunning
	})
	if err := b.Tasks.Cancel(b.inst.ID(), tk.ID); err != nil {
		t.Fatal(err)
	}
	_ = b.Wait(b.inst.ID(), tk)
	b.Settle = 200 * time.Millisecond
	if u, err = b.Get(b.Ctx, b.inst.ID(), u.ID); err != nil || u.Status != Failed || !strings.Contains(u.Check.Error, "canceló") || !u.Revertible || b.inst.Online() {
		t.Fatalf("%+v %v", u, err)
	}
	if u, err = b.undo(u.ID); err != nil || u.Status != Reverted || b.Jars(b.inst) != "Uno-1.0.jar" {
		t.Errorf("%+v %v", u, err)
	}
}

func TestRecoverAfterACut(t *testing.T) {
	b := setup(t)
	b.Publish(lab.Release{ID: "Uno", Version: "1.0"})
	b.install("Uno")
	b.Publish(lab.Release{ID: "Uno", Version: "2.0"})
	u, err := b.do(Request{Kind: Content}, RunOptions{})
	if err != nil {
		t.Fatal(err)
	}
	cut := func(phase Phase, status Status, auto bool) (resume func()) {
		t.Helper()
		x := u
		x.instance, x.Status, x.Phase, x.AutoRevert, x.FinishedAt = b.inst.ID(), status, phase, auto, nil
		if err := b.save(b.Ctx, x); err != nil {
			t.Fatal(err)
		}
		return b.Recover(b.Ctx)
	}
	get := func() Update {
		t.Helper()
		x, err := b.Get(b.Ctx, b.inst.ID(), u.ID)
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	if cut(PhaseCheck, Running, true) != nil || get().Status != Failed || !get().Revertible || b.inst.View().Install.Status != instance.InstallReady {
		t.Errorf("a mitad de la comprobación solo se avisa: %+v", get())
	}
	if cut(PhaseApply, Running, false) != nil || b.inst.View().Install.Status != instance.InstallFailed {
		t.Errorf("a mitad del cambio no se puede encender: %+v", b.inst.View().Install)
	}
	if _, err := b.Manager.Start(b.inst.ID()); err == nil {
		t.Error("no se puede encender")
	}
	resume := cut(PhaseApply, Running, true)
	if resume == nil {
		t.Fatal("se pidió que volviera sola")
	}
	resume()
	b.Until("vuelta sola", func() bool { return get().Status == Reverted && get().Task == "" })
	if b.Jars(b.inst) != "Uno-1.0.jar" || b.inst.View().Install.Status != instance.InstallReady || get().RevertedBy != systemUser {
		t.Errorf("%+v", get())
	}
	if b.Recover(b.Ctx) != nil {
		t.Error("ya no queda nada a medias")
	}
	if resume := cut(PhaseRevert, Reverting, false); resume == nil {
		t.Error("una marcha atrás cortada se repite")
	}
}

func TestPlanRejects(t *testing.T) {
	b := setup(t)
	for _, r := range []Request{{}, {Kind: "otra"}, {Kind: Content, IDs: []string{"Nada"}}, {Kind: Server, MCVersion: "../x"}, {Kind: Server, Loader: "1.0"}, {Kind: Server, MCVersion: "26.9"}, {Kind: Modpack, Token: "nada"}} {
		if _, err := b.Preview(b.Ctx, b.inst, r); err == nil {
			t.Errorf("%+v aceptado", r)
		}
	}
	b.inst.SetInstalled("rota")
	if _, err := b.Preview(b.Ctx, b.inst, Request{Kind: Server}); !fault.Is(err, fault.KindConflict) {
		t.Error(err)
	}
}

func TestTheReviewExplainsWhyItDidNotStart(t *testing.T) {
	b := setup(t)
	b.Publish(lab.Release{ID: "Uno", Version: "1.0"})
	b.install("Uno")
	b.Publish(lab.Release{ID: "Uno", Version: "2.0", Mark: lab.Kills + "\ndepend: [Vault]"})
	u, err := b.do(Request{Kind: Content}, RunOptions{})
	if err == nil || len(u.Check.Findings) != 1 || u.Check.Findings[0].Code != "missing_dependency" || !strings.Contains(u.Error, "Falta «Vault»") {
		t.Errorf("%+v %v", u, err)
	}
}

func TestConcurrentRevertRunsOnlyOnce(t *testing.T) {
	b := setup(t)
	b.Settle = 20 * time.Millisecond
	b.Publish(lab.Release{ID: "Uno", Version: "1.0"})
	b.install("Uno")
	b.Publish(lab.Release{ID: "Uno", Version: "2.0"})
	u, err := b.do(Request{Kind: Content}, RunOptions{})
	if err != nil || !u.Revertible {
		t.Fatalf("%+v %v", u, err)
	}

	const workers = 8
	start := make(chan struct{})
	type outcome struct {
		tk  task.Task
		err error
	}
	results := make(chan outcome, workers)
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			tk, err := b.Revert(b.Ctx, b.inst, u.ID, "ana")
			results <- outcome{tk, err}
		}()
	}
	close(start)
	wg.Wait()
	close(results)

	var won []task.Task
	conflicts := 0
	for res := range results {
		switch {
		case res.err == nil:
			won = append(won, res.tk)
		case fault.Is(res.err, fault.KindConflict):
			conflicts++
		default:
			t.Errorf("error inesperado en carrera: %v", res.err)
		}
	}
	if len(won) != 1 || conflicts != workers-1 {
		t.Fatalf("solo una reversión debía arrancar: ganaron %d, conflictos %d", len(won), conflicts)
	}
	if err := b.Wait(b.inst.ID(), won[0]); err != nil {
		t.Fatalf("la reversión ganadora falló: %v", err)
	}
	got, err := b.Get(b.Ctx, b.inst.ID(), u.ID)
	if err != nil || got.Status != Reverted || got.Revertible || b.Jars(b.inst) != "Uno-1.0.jar" {
		t.Fatalf("%+v %v %s", got, err, b.Jars(b.inst))
	}
	// Tras deshacer, no se puede volver a deshacer ni la instancia quedó reservada.
	if _, err := b.Revert(b.Ctx, b.inst, u.ID, "ana"); !fault.Is(err, fault.KindConflict) {
		t.Errorf("segunda reversión: %v", err)
	}
	release, err := b.inst.Seize("libre")
	if err != nil {
		t.Fatalf("la instancia quedó bloqueada tras rechazar la segunda reversión: %v", err)
	}
	release()
}
