package task

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"testing"

	"github.com/skulls562/colmena/internal/fault"
)

var ctx = context.Background()

func runner(t *testing.T) (*Runner, func() []Task) {
	var mu sync.Mutex
	var seen []Task
	r := NewRunner(slog.New(slog.DiscardHandler), func(_ string, task Task) { mu.Lock(); seen = append(seen, task); mu.Unlock() })
	t.Cleanup(r.Shutdown)
	return r, func() []Task { mu.Lock(); defer mu.Unlock(); return seen }
}

func TestTaskLifecycle(t *testing.T) {
	r, seen := runner(t)
	after := make(chan error, 1)
	started, err := r.Start(Spec{Instance: "i", Kind: "k", User: "admin", Ref: "x", After: func(err error) { after <- err },
		Run: func(_ context.Context, p *Progress) error {
			p.Step("copiando", 10)
			p.Add(4)
			p.Add(6)
			p.Message("listo")
			return nil
		}})
	if err != nil || started.Status != Queued {
		t.Fatalf("%+v, %v", started, err)
	}
	if err := r.Wait(ctx, "i", started.ID); err != nil {
		t.Fatal(err)
	}
	got, _ := r.Get("i", started.ID)
	if got.Status != Done || got.Done != 10 || got.Total != 10 || got.Message != "listo" || got.Ref != "x" || !got.Finished() || <-after != nil {
		t.Errorf("%+v", got)
	}
	if list := seen(); len(list) < 3 || list[0].Status != Queued {
		t.Errorf("eventos: %+v", list)
	}
}

func TestOnePerInstanceAndCancel(t *testing.T) {
	r, _ := runner(t)
	wait := func(c context.Context, _ *Progress) error { <-c.Done(); return c.Err() }
	a, _ := r.Start(Spec{Instance: "a", Run: wait})
	if _, err := r.Start(Spec{Instance: "a", Run: wait}); !fault.Is(err, fault.KindConflict) {
		t.Errorf("dos a la vez: %v", err)
	}
	// Con los huecos ocupados, la tercera espera en cola y aun así se puede cancelar.
	b, _ := r.Start(Spec{Instance: "b", Run: wait})
	c, _ := r.Start(Spec{Instance: "c", Run: wait})
	// Una descarga no espera a esos huecos.
	d0, _ := r.Start(Spec{Instance: "red", Network: true, Run: func(context.Context, *Progress) error { return nil }})
	if err := r.Wait(ctx, "red", d0.ID); err != nil {
		t.Error(err)
	}
	for id, instance := range map[string]string{a.ID: "a", b.ID: "b", c.ID: "c"} {
		if err := r.Cancel(instance, id); err != nil {
			t.Fatal(err)
		}
		if err := r.Wait(ctx, instance, id); !errors.Is(err, context.Canceled) {
			t.Errorf("%v", err)
		}
		if got, _ := r.Get(instance, id); got.Status != Canceled {
			t.Errorf("%+v", got)
		}
	}
	if err := r.Cancel("a", a.ID); !fault.Is(err, fault.KindConflict) {
		t.Errorf("cancelar lo terminado: %v", err)
	}
	for _, err := range []error{r.Cancel("a", "nada"), r.Wait(ctx, "a", "nada")} {
		if !fault.Is(err, fault.KindNotFound) {
			t.Errorf("%v", err)
		}
	}
	short, cancel := context.WithCancel(ctx)
	d, _ := r.Start(Spec{Instance: "a", Run: wait})
	cancel()
	if err := r.Wait(short, "a", d.ID); !errors.Is(err, context.Canceled) {
		t.Errorf("Wait debe cancelar la tarea: %v", err)
	}
}

func TestFailuresHideInternals(t *testing.T) {
	r, _ := runner(t)
	for i, c := range []struct {
		err  error
		want string
	}{{errors.New(`open C:\secreto`), "algo falló en el servidor; revisa su registro"}, {fault.NoSpace("no cabe"), "no cabe"}} {
		task, _ := r.Start(Spec{Instance: "i", Run: func(context.Context, *Progress) error { return c.err }})
		_ = r.Wait(ctx, "i", task.ID)
		if got, _ := r.Get("i", task.ID); got.Status != Failed || got.Error != c.want {
			t.Errorf("%d: %+v", i, got)
		}
	}
	boom, _ := r.Start(Spec{Instance: "i", Run: func(context.Context, *Progress) error { panic("x") }})
	if err := r.Wait(ctx, "i", boom.ID); err == nil {
		t.Error("un fallo interno debe contar como error")
	}
	for range 2 * keepFinished {
		task, _ := r.Start(Spec{Instance: "i", Run: func(context.Context, *Progress) error { return nil }})
		_ = r.Wait(ctx, "i", task.ID)
	}
	if n := len(r.List("i")); n != keepFinished {
		t.Errorf("%d tareas guardadas", n)
	}
	r.Forget("i")
	if len(r.List("i")) != 0 {
		t.Error("no olvidó")
	}
	r.Shutdown()
	if _, err := r.Start(Spec{Instance: "i"}); !fault.Is(err, fault.KindConflict) {
		t.Errorf("tras cerrar: %v", err)
	}
	var nothing *Progress
	nothing.Add(1) // quien no quiere avance pasa nil
	nothing.StepCoded("x", "k", nil, 0)
	nothing.MessageCoded("x", "k", nil)
}

func TestCodedFields(t *testing.T) {
	r, _ := runner(t)
	started, err := r.Start(Spec{Instance: "i", Kind: "k",
		Run: func(_ context.Context, p *Progress) error {
			p.StepCoded("Descargando 2 archivos", "content.step.download", map[string]string{"n": "2"}, 10)
			p.MessageCoded("La copia terminó con 1 avisos", "backup.msg.warnings", map[string]string{"n": "1"})
			return nil
		}})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Wait(ctx, "i", started.ID); err != nil {
		t.Fatal(err)
	}
	got, _ := r.Get("i", started.ID)
	if got.StepCode != "content.step.download" || got.StepParams["n"] != "2" || got.MessageCode != "backup.msg.warnings" || got.MessageParams["n"] != "1" {
		t.Errorf("%+v", got)
	}
	plain, _ := r.Start(Spec{Instance: "i", Kind: "k",
		Run: func(_ context.Context, p *Progress) error {
			p.StepCoded("a", "code.a", map[string]string{"k": "v"}, 1)
			p.Step("b", 0)
			return errors.New("boom")
		}})
	_ = r.Wait(ctx, "i", plain.ID)
	got, _ = r.Get("i", plain.ID)
	if got.StepCode != "" || got.StepParams != nil || got.ErrorCode != "task.internal" {
		t.Errorf("%+v", got)
	}
	known, _ := r.Start(Spec{Instance: "i", Kind: "k", Run: func(context.Context, *Progress) error {
		return fault.WithCode(fault.Conflict("no se puede"), "code.no", map[string]string{"k": "v"})
	}})
	_ = r.Wait(ctx, "i", known.ID)
	got, _ = r.Get("i", known.ID)
	if got.Error != "no se puede" || got.ErrorCode != "code.no" || got.ErrorParams["k"] != "v" {
		t.Errorf("%+v", got)
	}
	canceled, _ := r.Start(Spec{Instance: "i", Kind: "k",
		Run: func(c context.Context, _ *Progress) error { <-c.Done(); return c.Err() }})
	_ = r.Cancel("i", canceled.ID)
	_ = r.Wait(ctx, "i", canceled.ID)
	got, _ = r.Get("i", canceled.ID)
	if got.ErrorCode != "task.canceled" {
		t.Errorf("%+v", got)
	}
}
