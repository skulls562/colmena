package hub

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/skulls562/colmena/internal/discord/hublink"
)

const (
	ana  = "111111111111111111"
	beto = "222222222222222222"
)

// pair son dos Colmena, cada una con su persona.
func pair(t *testing.T) (w *world, a, b *colmena) {
	w = newWorld(t, quick())
	a, b = w.connect(newKey(t)), w.connect(newKey(t))
	a.link(ana)
	b.link(beto)
	return w, a, b
}

func TestEachOrderGoesToItsOwnColmena(t *testing.T) {
	w, a, b := pair(t)
	// Las dos tienen un servidor con el mismo identificador: no importa, la ruta sale de quién escribe.
	token := w.discord.command(ana, "encender", "servidor", "mismo", "otra", "cosa")
	i := a.next()
	if i.Kind != hublink.KindCommand || i.Name != "encender" || i.Person != ana || i.Username != "" || len(i.Options) != 1 || i.Options["servidor"] != "mismo" {
		t.Errorf("%+v", i)
	}
	b.nothing()
	a.must(hublink.TypeEdit, text(i.Ref, "Encendiendo mismo"))
	if got := w.discord.answer(token); !strings.Contains(got.body, "Encendiendo mismo") || !strings.Contains(got.body, `"allowed_mentions":{"parse":[]}`) {
		t.Error(got)
	}
	w.discord.command(beto, "estado")
	if i := b.next(); i.Person != beto {
		t.Errorf("%+v", i)
	}
	a.nothing()
}

func TestAColmenaCannotAnswerForAnother(t *testing.T) {
	w, a, b := pair(t)
	token := w.discord.command(ana, "estado")
	ref := a.next().Ref
	message := hublink.Message{Content: "soy la otra"}
	// Ni aun conociendo la referencia, que es imposible de adivinar.
	for kind, data := range map[string]any{
		hublink.TypeEdit: text(ref, "soy la otra"), hublink.TypeFollow: text(ref, "soy la otra"), hublink.TypeLinked: hublink.Ref{Ref: ref},
		hublink.TypeChoices: hublink.Choices{Ref: ref},
	} {
		if err := b.do(kind, data); !errors.Is(err, hublink.Expired) {
			t.Errorf("%s: %v", kind, err)
		}
	}
	if err := b.do(hublink.TypeDirect, hublink.Direct{Person: ana, Message: message}); !errors.Is(err, hublink.Unlinked) {
		t.Error(err)
	}
	// Desvincular a alguien de otra contesta lo mismo que si no existiera, y no hace nada.
	b.must(hublink.TypeUnlink, hublink.Person{Person: ana})
	if len(w.discord.sent(token)) != 0 || len(w.discord.sent("dm"+ana)) != 0 || w.tag(ana) == "" {
		t.Error("la otra Colmena llegó a Ana")
	}
	a.must(hublink.TypeEdit, text(ref, "yo sí"))
	a.must(hublink.TypeDirect, hublink.Direct{Person: ana, Message: message})
}

func TestACodeBelongsToWhoAnnouncedIt(t *testing.T) {
	w, a, b := pair(t)
	const carla = "333333333333333333"
	hash := hublink.CodeHash("SECRE-TOOOO")
	a.must(hublink.TypeCode, hublink.Code{Hash: hash, Seconds: 600})
	if err := b.do(hublink.TypeCode, hublink.Code{Hash: hash, Seconds: 600}); !errors.Is(err, hublink.Refused) {
		t.Errorf("otra reclamó el mismo código: %v", err)
	}
	token := w.discord.command(carla, "vincular", "codigo", "secretoooo")
	ref := a.next().Ref
	b.nothing()
	// Sin confirmar, solo se puede decir por escrito que no valía.
	if err := a.do(hublink.TypeFollow, text(ref, "x")); !errors.Is(err, hublink.Refused) {
		t.Error(err)
	}
	if err := a.do(hublink.TypeEdit, hublink.Answer{Ref: ref, Message: buttons("x:1")}); !errors.Is(err, hublink.Refused) {
		t.Error(err)
	}
	if err := a.do(hublink.TypeDirect, hublink.Direct{Person: carla, Message: hublink.Message{Content: "x"}}); !errors.Is(err, hublink.Unlinked) {
		t.Error(err)
	}
	a.must(hublink.TypeEdit, text(ref, "no valía"))
	if got := w.discord.answer(token); !strings.Contains(got.body, "no valía") || w.tag(carla) != "" {
		t.Error(got)
	}
	// El código ya se gastó.
	if got := w.discord.answer(w.discord.command(carla, "vincular", "codigo", "secretoooo")); !strings.Contains(got.body, "no vale") {
		t.Error(got)
	}
	a.nothing()
	// Solo confirma una interacción que llevaba un código, y una vez.
	w.discord.command(ana, "estado")
	if err := a.do(hublink.TypeLinked, hublink.Ref{Ref: a.next().Ref}); !errors.Is(err, hublink.Expired) {
		t.Error(err)
	}
}

func TestButtonsOnlyWorkWithTheLinkThatMadeThem(t *testing.T) {
	w, a, b := pair(t)
	panel := func(c *colmena, person string) string {
		token := w.discord.command(person, "panel")
		c.must(hublink.TypeEdit, hublink.Answer{Ref: c.next().Ref, Message: buttons("p:stop:mismo")})
		return buttonID(t, w.discord.answer(token).body)
	}
	hers, his := panel(a, ana), panel(b, beto)
	if hers == his || !strings.HasSuffix(hers, ":p:stop:mismo") {
		t.Fatal(hers, his)
	}
	token := w.discord.press(ana, hers)
	i := a.next()
	if i.Kind != hublink.KindButton || i.CustomID != "p:stop:mismo" || !i.Private {
		t.Errorf("%+v", i)
	}
	a.must(hublink.TypeFollow, text(i.Ref, "¿seguro?"))
	if got := w.discord.answer(token); !strings.Contains(got.body, `"flags":64`) {
		t.Error("un mensaje aparte no salió en privado: ", got)
	}
	for _, id := range []string{his, "p:stop:mismo", ":p:stop:mismo", w.tag(ana), w.tag(ana) + ":", ""} {
		if got := w.discord.answer(w.discord.press(ana, id)); !strings.Contains(got.body, "ya no vale") {
			t.Errorf("%q: %v", id, got)
		}
	}
	// Al pasarse a la otra Colmena, sus botones de antes no llegan a ninguna.
	b.link(ana)
	if who := <-a.unlinked; who != ana {
		t.Error(who)
	}
	if got := w.discord.answer(w.discord.press(ana, hers)); !strings.Contains(got.body, "ya no vale") {
		t.Error(got)
	}
	a.nothing()
	b.nothing()
}

func TestChangingColmenaCutsWhatWasPending(t *testing.T) {
	w, a, b := pair(t)
	token := w.discord.command(ana, "panel")
	ref := a.next().Ref
	b.link(ana)
	for _, kind := range []string{hublink.TypeEdit, hublink.TypeFollow} {
		if err := a.do(kind, text(ref, "tarde")); !errors.Is(err, hublink.Unlinked) {
			t.Error(err)
		}
	}
	if len(w.discord.sent(token)) != 0 {
		t.Error("contestó después de perder el vínculo")
	}
	w.discord.command(ana, "estado")
	if b.next().Person != ana {
		t.Error("no llegó a la nueva")
	}
	a.nothing()
}

func TestUnlinkingNeedsNobody(t *testing.T) {
	w, a, _ := pair(t)
	if got := w.discord.answer(w.discord.command(ana, "desvincular")); !strings.Contains(got.body, "ya no está unido") {
		t.Error(got)
	}
	if who := <-a.unlinked; who != ana {
		t.Error(who)
	}
	if got := w.discord.answer(w.discord.command(ana, "estado")); !strings.Contains(got.body, "no está unido") {
		t.Error(got)
	}
	// No queda nada de esa Colmena.
	if list, err := w.hub.Accounts(context.Background()); err != nil || len(list) != 1 {
		t.Errorf("%+v %v", list, err)
	}
	// Y al revés, desde Colmena.
	a.link(ana)
	a.must(hublink.TypeUnlink, hublink.Person{Person: ana})
	if w.tag(ana) != "" {
		t.Error("sigue vinculada")
	}
}

func TestOfflineAndBack(t *testing.T) {
	w, a, b := pair(t)
	a.cut()
	<-a.ended
	eventually(t, "el aviso de que no hay conexión", func() bool {
		return strings.Contains(w.discord.answer(w.discord.command(ana, "estado")).body, "apagada o sin conexión")
	})
	b.nothing()
	// Al volver, la central dice quién sigue unido; lo que se le entregó a la conexión de antes ya no vale.
	again := w.connect(a.key)
	if len(again.People) != 1 || again.People[0] != ana {
		t.Error(again.People)
	}
	w.discord.command(ana, "estado")
	ref := again.next().Ref
	newer := w.connect(a.key)
	if err := <-again.ended; websocket.CloseStatus(err) != hublink.CloseReplaced {
		t.Error(err)
	}
	if err := newer.do(hublink.TypeEdit, text(ref, "x")); !errors.Is(err, hublink.Expired) {
		t.Error(err)
	}
}

func TestSuggestions(t *testing.T) {
	w, a, b := pair(t)
	ask := func(person string) string {
		return w.discord.send(person, 4, map[string]any{"data": map[string]any{"name": "apagar",
			"options": []any{map[string]any{"name": "servidor", "value": "ca", "focused": true}}}})
	}
	callbacks := func(token string) (out []string) {
		for _, c := range w.discord.sent("/callback") {
			if strings.Contains(c.path, token) {
				out = append(out, c.body)
			}
		}
		return out
	}
	token := ask(ana)
	i := a.next()
	list := hublink.Choices{Ref: i.Ref, Choices: []hublink.Choice{{Name: "Casa", Value: "a1"}}}
	if err := a.do(hublink.TypeEdit, text(i.Ref, "x")); !errors.Is(err, hublink.Expired) {
		t.Error(err)
	}
	a.must(hublink.TypeChoices, list)
	if got := callbacks(token); len(got) != 1 || !strings.Contains(got[0], `"value":"a1"`) {
		t.Error(got)
	}
	if err := a.do(hublink.TypeChoices, list); !errors.Is(err, hublink.Expired) {
		t.Errorf("contestó dos veces: %v", err)
	}
	// Si no contesta a tiempo, van vacías; después ya no puede. Igual para quien no está vinculado.
	token = ask(beto)
	late := b.next().Ref
	nobody := ask("999999999999999999")
	for _, x := range []string{token, nobody} {
		eventually(t, "las sugerencias vacías", func() bool { return len(callbacks(x)) == 1 })
		if got := callbacks(x); !strings.Contains(got[0], `"choices":[]`) {
			t.Error(got)
		}
	}
	if err := b.do(hublink.TypeChoices, hublink.Choices{Ref: late}); !errors.Is(err, hublink.Expired) {
		t.Error(err)
	}
}

func TestManagingFromTheTerminal(t *testing.T) {
	w, a, b := pair(t)
	ctx := context.Background()
	if err := w.hub.Disable(ctx, hublink.ID(a.key.Public().(edKey)), true); err != nil {
		t.Fatal(err)
	}
	if err := a.do(hublink.TypeDirect, hublink.Direct{Person: ana, Message: hublink.Message{Content: "x"}}); err == nil {
		t.Error("suspendida, sigue escribiendo")
	}
	if err := <-a.ended; websocket.CloseStatus(err) != hublink.CloseDisabled {
		t.Error(err)
	}
	if _, err := w.dial(a.key); websocket.CloseStatus(err) != hublink.CloseDisabled {
		t.Error(err)
	}
	if err := w.hub.Block(ctx, beto); err != nil {
		t.Fatal(err)
	}
	if err := b.do(hublink.TypeDirect, hublink.Direct{Person: beto, Message: hublink.Message{Content: "x"}}); !errors.Is(err, hublink.Unlinked) {
		t.Error(err)
	}
	before := len(w.discord.sent("/callback"))
	w.discord.command(beto, "estado")
	b.nothing()
	if len(w.discord.sent("/callback")) != before {
		t.Error("atendió a alguien bloqueado")
	}
	if err := w.hub.Unblock(ctx, beto); err != nil {
		t.Fatal(err)
	}
	b.link(beto)
	for _, err := range []error{w.hub.Unlink(ctx, "nadie"), w.hub.Unlink(ctx, "5"), w.hub.Block(ctx, "x"), w.hub.Unblock(ctx, beto), w.hub.Remove(ctx, "x"), w.hub.Disable(ctx, "x", true)} {
		if err == nil {
			t.Error("debía fallar")
		}
	}
	if err := w.hub.Remove(ctx, hublink.ID(b.key.Public().(edKey))); err != nil || w.tag(beto) != "" {
		t.Error(err)
	}
}

func TestASilentColmenaIsReported(t *testing.T) {
	w, a, b := pair(t)
	command := w.discord.command(ana, "estado")
	press := w.discord.press(ana, w.tag(ana)+":p:stop:x")
	first, second := a.next(), a.next()
	if first.Kind != hublink.KindCommand { // se reparten a la vez: pueden llegar en otro orden
		first, second = second, first
	}
	// Una respuesta que no se admite no cuenta como respuesta.
	if err := a.do(hublink.TypeEdit, hublink.Answer{Ref: first.Ref}); !errors.Is(err, hublink.Refused) {
		t.Error(err)
	}
	// Mientras calla, la otra sigue como si nada.
	start := time.Now()
	token := w.discord.command(beto, "estado")
	b.must(hublink.TypeEdit, text(b.next().Ref, "bien"))
	w.discord.answer(token)
	if took := time.Since(start); took > 500*time.Millisecond {
		t.Errorf("la otra tardó %s", took)
	}
	for _, token := range []string{command, press} {
		if got := w.discord.answer(token); !strings.Contains(got.body, "no contestó a tiempo") {
			t.Error(got)
		}
	}
	// Contestar tarde sigue sirviendo.
	a.must(hublink.TypeEdit, text(first.Ref, "tarde"))
	a.must(hublink.TypeFollow, text(second.Ref, "tarde"))
}
