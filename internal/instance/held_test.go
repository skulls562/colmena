package instance

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/template"
)

func TestDuplicateCopiesSettingsButNothingRisky(t *testing.T) {
	f := setup(t)
	restart := template.Restart{Enabled: true, MaxAttempts: 2, DelayS: 1}
	id := f.create(Input{Name: ptr("Original"), Autostart: ptr(true), Restart: &restart, Variables: map[string]any{"bots": 3}})
	original := f.view(id)
	copied, done, err := f.Duplicate(ctx, id, Input{Name: ptr("Original (pruebas)"), Tags: &[]string{"pruebas"}})
	if err != nil {
		t.Fatal(err)
	}
	v := copied.View()
	if v.Variables["bots"] != original.Variables["bots"] || v.Autostart || v.Restart.Enabled || v.Ports[0].Port != original.Ports[0].Port+1 || v.Tags[0] != "pruebas" || v.Install.Status != InstallInstalling {
		t.Errorf("%+v", v)
	}
	if _, err := f.Start(v.ID); !fault.Is(err, fault.KindConflict) {
		t.Errorf("a medio copiar no se enciende: %v", err)
	}
	if err := f.Delete(ctx, v.ID); !fault.Is(err, fault.KindConflict) {
		t.Errorf("ni se borra: %v", err)
	}
	// Lo guardado dice que no terminó: así un cierre de golpe no instala encima.
	records, err := f.store.Instances(ctx)
	if err != nil || len(records) != 2 {
		t.Fatal(len(records), err)
	}
	reopened, err := NewManager(ctx, f.opts)
	if err != nil {
		t.Fatal(err)
	}
	if again, _ := reopened.Get(v.ID); again.View().Install.Status != InstallFailed || again.View().Install.Error != halfCopied {
		t.Errorf("%+v", again.View().Install)
	}
	done(nil)
	if s := copied.View().Install; s.Status != InstallReady {
		t.Errorf("%+v", s)
	}
	dir := copied.Dir()
	if err := f.Purge(ctx, v.ID); err != nil {
		t.Fatal(err)
	}
	left, _ := filepath.Glob(filepath.Join(f.dir, "trash", v.ID+"*"))
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) || len(left) != 0 {
		t.Errorf("no debe quedar nada: %v %v", err, left)
	}
	if _, err := f.Get(id); err != nil {
		t.Error("la original sigue")
	}
}

func TestDuplicateRejects(t *testing.T) {
	f := setup(t)
	id := f.create(Input{})
	if _, _, err := f.Duplicate(ctx, "nada", Input{Name: ptr("x")}); !fault.Is(err, fault.KindNotFound) {
		t.Error(err)
	}
	if _, _, err := f.Duplicate(ctx, id, Input{}); !fault.Is(err, fault.KindInvalid) {
		t.Error(err)
	}
	port := f.view(id).Ports[0]
	if _, _, err := f.Duplicate(ctx, id, Input{Name: ptr("x"), Ports: map[string]int{port.Key: port.Port}}); !fault.Is(err, fault.KindConflict) {
		t.Errorf("el puerto de la original está cogido: %v", err)
	}
	copied, done, err := f.Duplicate(ctx, id, Input{Name: ptr("x")})
	if err != nil {
		t.Fatal(err)
	}
	done(errors.New("no cupo"))
	if s := copied.View().Install; s.Status != InstallFailed {
		t.Errorf("%+v", s)
	}
	if err := f.Purge(ctx, copied.ID()); err != nil {
		t.Error(err)
	}
	if n := len(f.List()); n != 1 {
		t.Errorf("quedan %d", n)
	}
}

func TestInstallHeldNeedsTheReservation(t *testing.T) {
	f := setup(t)
	id := f.create(Input{})
	i, _ := f.Get(id)
	nothing := func(string) {}
	if err := i.InstallHeld(ctx, nothing); err == nil {
		t.Error("sin reservarla no")
	}
	release, err := i.Seize("prueba")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if err := i.InstallHeld(ctx, nothing); err != nil || i.View().Install.Status != InstallReady {
		t.Errorf("%v %+v", err, i.View().Install)
	}
	i.SetInstalled("a medias")
	if s := i.View().Install; s.Status != InstallFailed || s.Error != "a medias" {
		t.Errorf("%+v", s)
	}
	i.SetInstalled("")
	broken := f.create(Input{Template: ptr("signal")})
	b, _ := f.Get(broken)
	free, err := b.Seize("prueba")
	if err != nil {
		t.Fatal(err)
	}
	b.tpl.Install = append(b.tpl.Install, template.Step{Extract: &template.Extract{Src: "falta.zip"}})
	if err := b.InstallHeld(ctx, nothing); err == nil || b.View().Install.Status != InstallFailed {
		t.Errorf("%v %+v", err, b.View().Install)
	}
	free()
}

func TestSparePortsSkipsOtherPrograms(t *testing.T) {
	f := setup(t)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	busy := l.Addr().(*net.TCPAddr).Port
	tpl := &template.Template{Ports: []template.Port{{Key: "game", Protocol: template.ProtocolTCP}}}
	got, err := f.sparePorts(tpl, map[string]int{"game": busy - 1}, nil)
	if err != nil || got["game"] <= busy {
		t.Errorf("%v %v; %d está ocupado", got, err, busy)
	}
	if _, err := f.sparePorts(tpl, map[string]int{"game": template.MaxPort}, nil); !fault.Is(err, fault.KindConflict) {
		t.Error(err)
	}
}

func TestPurgeHeldRequiresReservationAndDeletesAtomically(t *testing.T) {
	f := setup(t)
	id := f.create(Input{})
	i, err := f.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.PurgeHeld(ctx, id); err == nil {
		t.Fatal("PurgeHeld sin reserva no debe borrar")
	}
	release, err := i.Seize("se está importando")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := i.Use(); !fault.Is(err, fault.KindConflict) {
		t.Errorf("mientras está reservada nadie puede usarla: %v", err)
	}
	dir := i.Dir()
	if err := f.PurgeHeld(ctx, id); err != nil {
		t.Fatalf("PurgeHeld falló: %v", err)
	}
	release() // seguro llamarlo después
	if _, err := f.Get(id); !fault.Is(err, fault.KindNotFound) {
		t.Errorf("la instancia sigue existiendo: %v", err)
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("quedó la carpeta de la instancia: %v", err)
	}
	if left, _ := filepath.Glob(filepath.Join(f.dir, "trash", id+"*")); len(left) != 0 {
		t.Errorf("quedaron restos en la papelera: %v", left)
	}
}
