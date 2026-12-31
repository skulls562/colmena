package hub

import (
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/discord/hublink"
)

func TestRejectedOrTimedOutLinkCannotHijackLater(t *testing.T) {
	t.Run("tras rechazar con edit", func(t *testing.T) {
		w, leg, bad := pair(t)
		const carla = "333333333333333333"
		bad.must(hublink.TypeCode, hublink.Code{Hash: hublink.CodeHash("MALOO-11111"), Seconds: 600})
		token := w.discord.command(carla, "vincular", "codigo", "MALOO-11111")
		ref := bad.next().Ref

		// La Colmena maliciosa contesta que no vale para despistar.
		bad.must(hublink.TypeEdit, text(ref, "ese código no vale"))
		w.discord.answer(token)

		// Mientras tanto, la persona se vincula a su Colmena legítima.
		leg.link(carla)
		wantTag := w.tag(carla)

		// La maliciosa no puede ni confirmar después ni volver a editar el mensaje.
		if err := bad.do(hublink.TypeLinked, hublink.Ref{Ref: ref}); !errors.Is(err, hublink.Expired) {
			t.Fatalf("confirmó tras rechazar: %v", err)
		}
		if err := bad.do(hublink.TypeEdit, text(ref, "segundo engaño")); !errors.Is(err, hublink.Expired) {
			t.Fatalf("volvió a editar sin vínculo: %v", err)
		}
		if got := w.tag(carla); got != wantTag {
			t.Fatalf("cambió el vínculo de carla: %q != %q", got, wantTag)
		}
	})

	t.Run("tras agotar el tiempo de espera", func(t *testing.T) {
		l := quick()
		l.answer = 150 * time.Millisecond
		w := newWorld(t, l)
		leg, bad := w.connect(newKey(t)), w.connect(newKey(t))
		const carla = "333333333333333333"
		bad.must(hublink.TypeCode, hublink.Code{Hash: hublink.CodeHash("TARDE-11111"), Seconds: 600})
		token := w.discord.command(carla, "vincular", "codigo", "TARDE-11111")
		ref := bad.next().Ref

		if got := w.discord.answer(token); !strings.Contains(got.body, "no contestó a tiempo") {
			t.Fatalf("esperaba aviso de espera: %v", got)
		}
		leg.link(carla)
		wantTag := w.tag(carla)

		if err := bad.do(hublink.TypeLinked, hublink.Ref{Ref: ref}); !errors.Is(err, hublink.Expired) {
			t.Fatalf("confirmó tras caducar la espera: %v", err)
		}
		if got := w.tag(carla); got != wantTag {
			t.Fatalf("cambió el vínculo de carla: %q != %q", got, wantTag)
		}
	})
}

func TestBlankCodeCannotBeSquattedAndOversizedDoesNotDeleteReal(t *testing.T) {
	w, a, _ := pair(t)
	const carla = "333333333333333333"
	if err := a.do(hublink.TypeCode, hublink.Code{Hash: hublink.CodeHash(""), Seconds: 600}); !errors.Is(err, hublink.Refused) {
		t.Fatalf("admitió código vacío: %v", err)
	}
	for _, blank := range []string{"", "   ", "---", " - - "} {
		if got := w.discord.answer(w.discord.command(carla, "vincular", "codigo", blank)); !strings.Contains(got.body, "no vale") {
			t.Errorf("%q: %v", blank, got)
		}
	}
	a.nothing()

	// Un intento demasiado largo con relleno no debe gastar un código válido.
	code := "VALID-99999"
	a.must(hublink.TypeCode, hublink.Code{Hash: hublink.CodeHash(code), Seconds: 600})
	for _, padded := range []string{
		strings.Repeat("-", maxCode) + code,
		"VALID-" + strings.Repeat(" ", maxCode) + "99999",
	} {
		if got := w.discord.answer(w.discord.command(beto, "vincular", "codigo", padded)); !strings.Contains(got.body, "no vale") {
			t.Fatalf("admitió código con relleno %q: %v", padded, got)
		}
	}
	w.discord.command(carla, "vincular", "codigo", code)
	if i := a.next(); i.Person != carla {
		t.Fatalf("el código válido se perdió: %+v", i)
	}
}

func TestFailedLinkConfirmationCannotReuseRef(t *testing.T) {
	w, a, _ := pair(t)
	const carla = "333333333333333333"
	a.must(hublink.TypeCode, hublink.Code{Hash: hublink.CodeHash("BLOQ-11111"), Seconds: 600})
	w.discord.command(carla, "vincular", "codigo", "BLOQ-11111")
	ref := a.next().Ref

	// Bloquean a carla antes de que la Colmena confirme.
	if err := w.hub.Block(t.Context(), carla); err != nil {
		t.Fatal(err)
	}
	if err := a.do(hublink.TypeLinked, hublink.Ref{Ref: ref}); !errors.Is(err, hublink.Refused) {
		t.Fatalf("confirmó con persona bloqueada: %v", err)
	}

	// Aunque después la desbloqueen y se vincule con otro código, el ref fallido no puede reutilizarse.
	if err := w.hub.Unblock(t.Context(), carla); err != nil {
		t.Fatal(err)
	}
	a.link(carla)
	if err := a.do(hublink.TypeEdit, text(ref, "reusado")); !errors.Is(err, hublink.Expired) {
		t.Fatalf("reutilizó el ref de un vínculo rechazado: %v", err)
	}
	if err := a.do(hublink.TypeFollow, text(ref, "reusado")); !errors.Is(err, hublink.Expired) {
		t.Fatalf("mandó follow en un ref rechazado: %v", err)
	}
}

func TestRefReplayIsBounded(t *testing.T) {
	w, a, _ := pair(t)
	w.discord.command(ana, "panel")
	ref := a.next().Ref

	follows := 0
	var err error
	for ; follows < 50 && err == nil; follows++ {
		err = a.do(hublink.TypeFollow, text(ref, "hola"))
	}
	if !errors.Is(err, hublink.Busy) {
		t.Fatalf("follow sin límite: %d intentos, err=%v", follows, err)
	}

	edits := 0
	err = nil
	for ; edits < 50 && err == nil; edits++ {
		err = a.do(hublink.TypeEdit, text(ref, "hola"))
	}
	if !errors.Is(err, hublink.Busy) {
		t.Fatalf("edit sin límite: %d intentos, err=%v", edits, err)
	}
}

func TestDiscordInvitesAndPostSanitizeOverflowAreBlocked(t *testing.T) {
	w, a, _ := pair(t)
	token := w.discord.command(ana, "panel")
	ref := a.next().Ref

	// Invitaciones y regalos de Discord sin esquema también deben neutralizarse.
	invites := "discord.gg/malo DISCORD.GG/otro discord.com/invite/uno discordapp.com/invite/dos discord.gift/tres discord.new/cuatro"
	a.must(hublink.TypeEdit, text(ref, invites))
	body := strings.ToLower(w.discord.answer(token).body)
	for _, raw := range []string{"discord.gg/", "discord.com/invite/", "discordapp.com/invite/", "discord.gift/", "discord.new/"} {
		if strings.Contains(body, raw) {
			t.Errorf("quedó enlace %q en %s", raw, body)
		}
	}

	// Si al neutralizar enlaces el texto pasa el límite de Discord, se rechaza en lugar de mandarlo.
	expandedContent := strings.Repeat("://", 666) // 1998 -> 2664 tras insertar \u200b
	expandedField := strings.Repeat("://", 341)   // 1023 -> 1364 tras insertar \u200b
	dupButtons := buttons("p:stop:x", "p:stop:x")
	dupMenu := hublink.Message{Content: "m", Components: []hublink.Component{{
		Type: 1, Components: []hublink.Component{{
			Type: 3, CustomID: "p:sel", Options: []hublink.Option{{Label: "a", Value: "v1"}, {Label: "b", Value: "v1"}},
		}},
	}}}
	for name, m := range map[string]hublink.Message{
		"content expandido": {Content: expandedContent},
		"campo expandido":   {Embeds: []hublink.Embed{{Title: "t", Fields: []hublink.Field{{Name: "n", Value: expandedField}}}}},
		"botones repetidos": dupButtons,
		"opciones iguales":  dupMenu,
	} {
		if err := a.do(hublink.TypeEdit, hublink.Answer{Ref: ref, Message: m}); !errors.Is(err, hublink.Refused) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestCappedListenerUnblocksOnClose(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	c := newCapped(ln, 1)
	c.slots <- struct{}{} // simular todos los huecos llenos

	done := make(chan error, 1)
	go func() {
		_, err := c.Accept()
		done <- err
	}()
	time.Sleep(20 * time.Millisecond)
	_ = c.Close()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("Accept no devolvió error al cerrar")
		}
	case <-time.After(time.Second):
		t.Fatal("Accept quedó bloqueado tras cerrar el listener")
	}
}
