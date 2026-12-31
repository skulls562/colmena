package hub

import (
	"context"
	"strings"
	"time"

	"github.com/skulls562/colmena/internal/discord"
	"github.com/skulls562/colmena/internal/discord/hublink"
)

// commands son las órdenes que se reparten, y ninguna más. Apagar y reiniciar también salen de los botones, que solo
// puede haber puesto la propia Colmena.
var commands = map[string]bool{"panel": true, "estado": true, "jugadores": true, "encender": true, "apagar": true}

// say elige el idioma como el bot propio: español, salvo que su Discord esté en otro.
func say(in discord.Incoming, es, en string) hublink.Message {
	if in.Locale == "" || strings.HasPrefix(in.Locale, "es") {
		return hublink.Message{Content: es}
	}
	return hublink.Message{Content: en}
}

// interaction reparte lo que alguien escribió o pulsó. No espera a ninguna Colmena.
func (s *server) interaction(ctx context.Context, in discord.Incoming) {
	if !validPerson(in.Person) || !s.people.allow(in.Person) {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, restWithin)
	defer cancel()
	if blocked, err := s.db.isBlocked(ctx, in.Person); err != nil || blocked {
		if err != nil {
			s.log.Error("buscar a una persona", "error", err)
		}
		return
	}
	if len(in.Locale) > maxLocale {
		in.Locale = ""
	}
	if in.Kind == hublink.KindSuggest {
		s.suggestions(ctx, in)
		return
	}
	if err := s.discord.Admit(ctx, in); err != nil {
		s.log.Warn("contestar a Discord", "error", err)
		return
	}
	var problem *hublink.Message
	switch {
	case in.Kind == hublink.KindButton:
		problem = s.button(ctx, in)
	case in.Name == "vincular":
		problem = s.redeem(ctx, in)
	case in.Name == "desvincular":
		problem = s.leaveColmena(ctx, in)
	case commands[in.Name]:
		problem = s.deliver(ctx, in, "")
	default:
		m := say(in, "No conozco esa orden.", "I don't know that command.")
		problem = &m
	}
	if problem != nil {
		s.explain(ctx, in, *problem)
	}
}

// explain contesta la propia central. En un panel lo dice aparte, para no borrarlo.
func (s *server) explain(ctx context.Context, in discord.Incoming, m hublink.Message) {
	do := s.discord.Edit
	if in.Kind == hublink.KindButton && in.Private {
		do = s.discord.Follow
	}
	s.sent(do(ctx, in, m))
}

// target busca la Colmena de una persona. Con problem, no hay a quién entregar.
func (s *server) target(ctx context.Context, in discord.Incoming) (x *session, to route, problem *hublink.Message) {
	to, err := s.db.routeOf(ctx, in.Person)
	var m hublink.Message
	switch {
	case err != nil:
		s.log.Error("buscar un vínculo", "error", err)
		m = say(in, "No se pudo hacer. Vuelve a probar.", "That did not work. Try again.")
	case to.colmena == "":
		m = say(in, "Tu Discord no está unido a ninguna Colmena. En Colmena abre «Mi cuenta», pide un código y escribe /vincular.",
			"Your Discord is not linked to any Colmena. In Colmena open “My account”, get a code and type /vincular.")
	default:
		if x = s.session(to.colmena); x != nil {
			return x, to, nil
		}
		m = offline(in)
	}
	return nil, to, &m
}

func offline(in discord.Incoming) hublink.Message {
	return say(in, "Tu Colmena está apagada o sin conexión.", "Your Colmena is off or not connected.")
}

func oldButton(in discord.Incoming) *hublink.Message {
	m := say(in, "Ese botón ya no vale. Abre un panel nuevo con /panel.", "That button is no longer valid. Open a new panel with /panel.")
	return &m
}

func (s *server) button(ctx context.Context, in discord.Incoming) *hublink.Message {
	to, err := s.db.routeOf(ctx, in.Person)
	tag, id, _ := strings.Cut(in.CustomID, ":")
	if err == nil && to.colmena != "" && (tag != to.tag || id == "") || len(in.Values) > maxValues {
		return oldButton(in)
	}
	return s.deliver(ctx, in, tag)
}

// deliver entrega una interacción a la Colmena de esa persona y vigila que conteste. Con tag, tiene que seguir siendo el de
// su vínculo.
func (s *server) deliver(ctx context.Context, in discord.Incoming, tag string) *hublink.Message {
	x, to, problem := s.target(ctx, in)
	if problem != nil {
		return problem
	}
	out := hublink.Interaction{Kind: in.Kind, Person: in.Person, Locale: in.Locale, Private: in.Private}
	if in.Kind == hublink.KindButton {
		id, ok := strings.CutPrefix(in.CustomID, to.tag+":")
		if tag != to.tag || !ok || id == "" {
			return oldButton(in)
		}
		out.CustomID, out.Values = id, in.Values
	} else {
		out.Name, out.Options = in.Name, serverOption(in)
	}
	return s.hand(x, in, out, false)
}

// serverOption copia la única opción que tienen las órdenes repartidas.
func serverOption(in discord.Incoming) map[string]string {
	if name := in.Options["servidor"]; name != "" && size(name, 1, maxOption) {
		return map[string]string{"servidor": name}
	}
	return nil
}

// hand entrega y deja puesto el aviso por si no contesta.
func (s *server) hand(x *session, in discord.Incoming, out hublink.Interaction, linking bool) *hublink.Message {
	id, r := x.add(in, linking)
	out.Ref = id
	if !s.tell(x, hublink.TypeInteraction, 0, out) {
		x.drop(id)
		m := offline(in)
		return &m
	}
	s.work.Go(func() {
		late := time.NewTimer(s.limits.answer)
		defer late.Stop()
		select {
		case <-s.ctx.Done():
			return
		case <-r.answered:
			return
		case <-late.C:
		}
		if linking {
			x.expireLinking(id)
		}
		ctx, cancel := context.WithTimeout(s.ctx, restWithin)
		defer cancel()
		s.explain(ctx, in, say(in, "Tu Colmena no contestó a tiempo. Mira cómo va con /panel.", "Your Colmena did not answer in time. Check with /panel."))
	})
	return nil
}

// suggestions pide sugerencias; si no llegan a tiempo, van vacías.
func (s *server) suggestions(ctx context.Context, in discord.Incoming) {
	x, _, problem := s.target(ctx, in)
	if problem == nil && commands[in.Name] {
		id, r := x.add(in, false)
		if !s.tell(x, hublink.TypeInteraction, 0, hublink.Interaction{Ref: id, Kind: in.Kind, Person: in.Person, Locale: in.Locale, Name: in.Name, Options: serverOption(in)}) {
			x.drop(id)
		} else {
			s.work.Go(func() {
				late := time.NewTimer(s.suggest)
				defer late.Stop()
				select {
				case <-s.ctx.Done():
					return
				case <-r.answered:
					return
				case <-late.C:
				}
				if _, _, ok := x.answer(id, true); !ok {
					return // justo ahora la contestó
				}
				ctx, cancel := context.WithTimeout(s.ctx, restWithin)
				defer cancel()
				s.sent(s.discord.Suggest(ctx, in, nil))
			})
			return
		}
	}
	s.sent(s.discord.Suggest(ctx, in, nil))
}

// redeem entrega un código a la Colmena que lo anunció. Que valga y para qué cuenta lo dice ella.
func (s *server) redeem(ctx context.Context, in discord.Incoming) *hublink.Message {
	if !s.tries.allow(in.Person) {
		m := say(in, "Demasiados intentos; espera unos minutos.", "Too many attempts; wait a few minutes.")
		return &m
	}
	invalid := func() *hublink.Message {
		m := say(in, "Ese código no vale o ya caducó; pide otro en Colmena.", "That code is not valid or has expired; get a new one in Colmena.")
		return &m
	}
	typed := in.Options["codigo"]
	if len(typed) > maxCode {
		return invalid()
	}
	hash := hublink.CodeHash(typed)
	if hash == emptyCodeHash {
		return invalid()
	}
	s.mu.Lock()
	c, ok := s.codes[hash]
	delete(s.codes, hash) // sirve una vez, valga o no
	s.mu.Unlock()
	if !ok || time.Now().After(c.expires) {
		return invalid()
	}
	if disabled, err := s.db.isDisabled(ctx, c.from.id); err != nil || disabled {
		if err != nil {
			s.log.Error("comprobar una Colmena", "error", err)
		}
		return invalid()
	}
	name := []rune(in.Username)
	return s.hand(c.from, in, hublink.Interaction{
		Kind: in.Kind, Person: in.Person, Locale: in.Locale, Name: in.Name, Options: map[string]string{"codigo": typed},
		Username: string(name[:min(len(name), maxUsername)]),
	}, true)
}

// leaveColmena desvincula sin contar con la Colmena: tiene que servir también si está apagada o no hace caso.
func (s *server) leaveColmena(ctx context.Context, in discord.Incoming) *hublink.Message {
	id, err := s.db.unlink(ctx, in.Person, "")
	if err != nil {
		s.log.Error("desvincular a una persona", "error", err)
		m := say(in, "No se pudo hacer. Vuelve a probar.", "That did not work. Try again.")
		return &m
	}
	if id != "" {
		s.unlinked(id, in.Person)
	}
	m := say(in, "Tu Discord ya no está unido a ninguna Colmena.", "Your Discord is no longer linked to any Colmena.")
	return &m
}
