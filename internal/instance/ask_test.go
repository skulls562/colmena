package instance

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/console"
	"github.com/skulls562/colmena/internal/fault"
)

// shown son las líneas que ve quien mira la consola.
func shown(i *Instance) []string {
	events, sub := i.Subscribe(consoleLines)
	sub.Cancel()
	var out []string
	for _, e := range events {
		if e.Type == console.EventLine {
			out = append(out, e.Text)
		}
	}
	return out
}

func TestAskKeepsTheAnswerOutOfTheConsole(t *testing.T) {
	f := setup(t)
	rec := &recorder{}
	f.Observe(rec.add)
	id := f.create(Input{Variables: map[string]any{"bots": 0}})
	i, _ := f.Get(id)
	saved := func(line string) (mine, last bool) {
		mine = strings.HasSuffix(line, "Mundo guardado")
		return mine, mine
	}
	wantKind(t, i.Ask(ctx, "save x", saved), fault.KindConflict, "")
	if _, err := f.Start(id); err != nil {
		t.Fatal(err)
	}
	if err := i.AwaitReady(ctx); err != nil {
		t.Fatal(err)
	}
	limited, cancel := context.WithTimeout(ctx, patience)
	defer cancel()
	if err := i.Ask(limited, "save x", saved); err != nil {
		t.Fatal(err)
	}
	has := func(text string) bool {
		return slices.ContainsFunc(shown(i), func(l string) bool { return strings.Contains(l, text) })
	}
	if has("Mundo guardado") || has("save x") || rec.line("Mundo guardado") {
		t.Errorf("no debía verse: %q", shown(i))
	}

	// Sin respuesta, se rinde cuando vence el plazo y no se queda con nada más.
	short, stop := context.WithTimeout(ctx, 50*time.Millisecond)
	defer stop()
	never := func(string) (bool, bool) { return false, false }
	if err := i.Ask(short, "child", never); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("%v", err)
	}
	if err := f.Command(id, "save y"); err != nil {
		t.Fatal(err)
	}
	f.until(id, "se ve lo que pidió una persona", func(View) bool { return has("Mundo guardado") })

	// Lo que escribe un jugador nunca es la respuesta.
	chat, stop2 := context.WithTimeout(ctx, 300*time.Millisecond)
	defer stop2()
	err := i.Ask(chat, "say Mundo guardado", saved)
	if !errors.Is(err, context.DeadlineExceeded) || !has("<Servidor> Mundo guardado") {
		t.Errorf("%v, %q", err, shown(i))
	}
	wantKind(t, i.Ask(ctx, "a\nstop", never), fault.KindInvalid, "text")

	// Dos a la vez no: se mezclarían las respuestas. Si se apaga, no espera para siempre.
	done := make(chan error, 1)
	go func() { done <- i.Ask(ctx, "child", never) }()
	f.until(id, "la primera en marcha", func(View) bool { i.mu.Lock(); defer i.mu.Unlock(); return i.run.question != nil })
	wantKind(t, i.Ask(ctx, "child", never), fault.KindConflict, "")
	if err := i.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		wantKind(t, err, fault.KindConflict, "")
	case <-time.After(patience):
		t.Fatal("sigue esperando")
	}
}
