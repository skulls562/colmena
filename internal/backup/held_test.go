package backup

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/task"
)

// within corre algo como lo haría una tarea que ya tiene la instancia reservada.
func (f *fixture) within(do func(ctx context.Context, p *task.Progress) error) error {
	f.t.Helper()
	release, err := f.inst.Seize("prueba")
	must(f.t, err)
	defer release()
	return f.wait(f.Tasks.Start(task.Spec{Instance: f.id, Kind: "prueba", Run: do}))
}

func (f *fixture) take(reason Reason) Backup {
	f.t.Helper()
	var b Backup
	must(f.t, f.within(func(ctx context.Context, p *task.Progress) (err error) {
		b, err = f.Take(ctx, f.inst, Request{Reason: reason, User: "ana"}, p)
		return err
	}))
	return b
}

func TestTakeAndRestoreInsideATask(t *testing.T) {
	f := setup(t, "testgame")
	f.write("mundo/partida.txt", "original")
	set := defaults()
	set.Exclude = []string{"mundo/**"} // lo que el usuario no quiere en sus copias sí va en la previa
	_, err := f.SetSettings(ctx, f.id, set)
	must(t, err)
	b := f.take(ReasonPreUpdate)
	if b.Status != StatusReady || b.Reason != ReasonPreUpdate || b.Files != 2 {
		t.Fatalf("%+v", b)
	}
	f.write("mundo/partida.txt", "nuevo")
	must(t, f.within(func(ctx context.Context, p *task.Progress) error {
		blocked, err := f.RestoreHeld(ctx, f.inst, b.ID, "ana", p)
		if blocked {
			t.Error("no quedó a medias")
		}
		return err
	}))
	if f.read("mundo/partida.txt") != "original" {
		t.Errorf("%q", f.read("mundo/partida.txt"))
	}
	if _, err := f.RestoreHeld(ctx, f.inst, "nada", "", nil); !fault.Is(err, fault.KindNotFound) {
		t.Error(err)
	}
	if err := f.within(func(ctx context.Context, p *task.Progress) error {
		_, err := f.Take(ctx, f.inst, Request{Name: "a\x00"}, p)
		return err
	}); !fault.Is(err, fault.KindInvalid) {
		t.Error(err)
	}
}

func TestPreUpdateCopiesHaveTheirOwnRetention(t *testing.T) {
	f := setup(t, "testgame")
	f.backup(Request{})
	first := f.take(ReasonPreUpdate)
	release := f.Hold(first.ID)
	for range keepPreUpdate + 1 {
		f.take(ReasonPreUpdate)
	}
	count := map[Reason]int{}
	list, err := f.List(ctx, f.id)
	must(t, err)
	for _, b := range list {
		count[b.Reason]++
	}
	if count[ReasonManual] != 1 || count[ReasonPreUpdate] != keepPreUpdate+1 {
		t.Errorf("%v: la que alguien necesita no caduca", count)
	}
	if _, err := f.Delete(ctx, f.id, first.ID); !fault.Is(err, fault.KindConflict) {
		t.Errorf("ni se borra a mano: %v", err)
	}
	if err := f.Forget(ctx, f.id); !fault.Is(err, fault.KindConflict) {
		t.Error(err)
	}
	release()
	release()
	must(t, f.Forget(ctx, f.id))
	if list, _ := f.List(ctx, f.id); len(list) != 0 {
		t.Errorf("quedan %d", len(list))
	}
}

func TestUnpackFillsAnotherFolder(t *testing.T) {
	f := setup(t, "testgame")
	f.write("mundo/partida.txt", "original")
	b := f.take(ReasonStaging)
	dir := t.TempDir()
	must(t, f.within(func(ctx context.Context, p *task.Progress) error { return f.Unpack(ctx, f.id, b.ID, dir, p) }))
	if data, err := os.ReadFile(filepath.Join(dir, "mundo", "partida.txt")); err != nil || string(data) != "original" {
		t.Errorf("%q %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".colmena", "copia.json")); err == nil {
		t.Error("el manifiesto no es de la instancia")
	}
	data, err := os.ReadFile(f.file(b))
	must(t, err)
	data[len(data)/2] ^= 0xff
	must(t, os.WriteFile(f.file(b), data, 0o600))
	if err := f.Unpack(ctx, f.id, b.ID, t.TempDir(), nil); !fault.Is(err, fault.KindConflict) {
		t.Errorf("una copia dañada no se extrae: %v", err)
	}
}
