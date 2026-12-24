package assistant

import (
	"errors"
	"testing"

	"github.com/skulls562/colmena/internal/mc/doctor"
)

// Sin ajustes guardados el asistente está apagado: ninguna operación abre una conexión de red
// (ni siquiera crea el proveedor) y todas contestan que está apagado. Colmena funciona completa sin él.
func TestOffByDefaultNeverConnects(t *testing.T) {
	r := setup(t)
	delete(r.mem.data, settingsKey)
	connects := 0
	r.Service.o.Connect = func(Settings, string) (Provider, error) {
		connects++
		return nil, errors.New("no debería conectar")
	}
	var off *ErrOff
	if _, err := r.Ask(ctx, Question{User: "a", Instance: "i1", Text: "hola"}); !errors.As(err, &off) {
		t.Errorf("Ask: %v", err)
	}
	// Armar un servidor con texto libre sigue funcionando sin IA: cae a las reglas del formulario.
	if _, err := r.Plan(ctx, "a", Answers{Text: "un servidor con amigos"}); err != nil {
		t.Errorf("Plan con texto libre: %v", err)
	}
	if _, err := r.Explain(ctx, doctor.Evidence{Instance: "i1"}); !errors.As(err, &off) {
		t.Errorf("Explain: %v", err)
	}
	if v, err := r.Settings(ctx); err != nil || v.Enabled || v.Ready {
		t.Errorf("ajustes de fábrica: %+v %v", v, err)
	}
	if _, err := r.Conversation(ctx, "i1"); err != nil {
		t.Errorf("Conversation: %v", err)
	}
	// Y sin texto libre ni se plantea usar la IA.
	if _, err := r.Plan(ctx, "a", Answers{Kind: "plugins", Style: "survival", Players: 5}); err != nil {
		t.Errorf("Plan sin IA: %v", err)
	}
	if connects != 0 {
		t.Errorf("el asistente apagado abrió %d conexiones", connects)
	}
}
