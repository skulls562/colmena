package discord

import (
	"context"
	"slices"
	"sync"
	"time"
)

// Lo que hace que un mensaje se actualice solo cuando la acción pedida termina. Se sigue mientras viva el token de la
// pulsación (15 minutos): https://docs.discord.com/developers/interactions/receiving-and-responding

const (
	tokenLife  = 14 * time.Minute
	maxFollow  = 100
	maxEvents  = 256
	drawWithin = 15 * time.Second
)

// EventKind es algo que le pasó a un servidor.
type EventKind string

// Sucesos que entiende el bot.
const (
	EventReady   EventKind = "ready"
	EventStopped EventKind = "stopped"
	EventCrashed EventKind = "crashed"
	EventJoin    EventKind = "join"
	EventLeave   EventKind = "leave"
)

// Event es un suceso de un servidor; Player solo en entradas y salidas.
type Event struct {
	Server string
	Kind   EventKind
	Player string
}

// Observe recibe un suceso sin esperar a nada: se puede llamar con una instancia bloqueada.
func (b *Bot) Observe(e Event) {
	select {
	case b.events <- e:
	default:
		b.log.Warn("demasiados sucesos a la vez; el bot de Discord descarta uno")
	}
}

// drawer vuelve a pintar un mensaje con una línea sobre cómo va lo pedido.
type drawer func(ctx context.Context, notice string)

// following es un mensaje pendiente de una acción.
type following struct {
	server  string
	name    string
	action  Action
	draw    drawer
	got     EventKind // llegó antes de estar listo para pintar
	armed   bool
	expires time.Time
}

type savedClick struct {
	i       interaction
	expires time.Time
}

type follow struct {
	mu    sync.Mutex
	list  []*following
	clock map[string]savedClick // última pulsación en cada panel fijado
	moves map[string]*moves     // entradas y salidas sin avisar, por servidor
	sent  map[string][]time.Time
	dms   map[string]string // canal directo de cada persona
}

func newFollow() follow {
	return follow{clock: map[string]savedClick{}, moves: map[string]*moves{}, sent: map[string][]time.Time{}, dms: map[string]string{}}
}

func (f *follow) remember(message string, i interaction) {
	f.mu.Lock()
	defer f.mu.Unlock()
	now := time.Now()
	for id, c := range f.clock {
		if now.After(c.expires) || len(f.clock) >= maxFollow {
			delete(f.clock, id)
		}
	}
	f.clock[message] = savedClick{i, now.Add(tokenLife)}
}

func (f *follow) recall(message string) (interaction, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.clock[message]
	return c.i, ok && time.Now().Before(c.expires)
}

func (f *follow) add(w *following) {
	f.mu.Lock()
	defer f.mu.Unlock()
	now := time.Now()
	f.list = slices.DeleteFunc(f.list, func(x *following) bool { return now.After(x.expires) })
	if len(f.list) >= maxFollow {
		f.list = f.list[1:]
	}
	f.list = append(f.list, w)
}

func (f *follow) drop(w *following) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.list = slices.DeleteFunc(f.list, func(x *following) bool { return x == w })
}

// finishes dice si ese suceso es el final de la acción.
func finishes(a Action, k EventKind) bool {
	switch k {
	case EventCrashed, EventStopped:
		return true
	case EventReady:
		return a != ActionStop
	}
	return false
}

// settle pinta lo que esperaba ese suceso.
func (b *Bot) settle(ctx context.Context, e Event) {
	f := &b.follow
	f.mu.Lock()
	var ready []*following
	now := time.Now()
	f.list = slices.DeleteFunc(f.list, func(w *following) bool {
		if now.After(w.expires) {
			return true
		}
		if w.server != e.Server || !finishes(w.action, e.Kind) {
			return false
		}
		w.got = e.Kind
		if w.armed {
			ready = append(ready, w)
		}
		return w.armed
	})
	f.mu.Unlock()
	for _, w := range ready {
		w.draw(ctx, outcome(w.name, w.action, e.Kind))
	}
}

// power hace la acción y deja cada mensaje siguiendo cómo acaba.
func (b *Bot) power(ctx context.Context, account string, s Server, action Action, shown []drawer) error {
	list := make([]*following, len(shown))
	for i, draw := range shown {
		list[i] = &following{server: s.ID, name: s.Name, action: action, draw: draw, expires: time.Now().Add(tokenLife)}
		b.follow.add(list[i]) // antes de actuar: el suceso puede llegar enseguida
	}
	if err := b.panel.Power(ctx, account, s.ID, action); err != nil {
		for _, w := range list {
			b.follow.drop(w)
		}
		return err
	}
	for _, w := range list {
		w.draw(ctx, outcome(s.Name, action, ""))
		b.follow.mu.Lock()
		w.armed = true
		got := w.got
		b.follow.mu.Unlock()
		if got != "" {
			b.follow.drop(w)
			w.draw(ctx, outcome(s.Name, action, got))
		}
	}
	return nil
}

func outcome(name string, action Action, done EventKind) string {
	n := "**" + escape(name) + "**"
	switch done {
	case "":
		switch action {
		case ActionStart:
			return "⏳ Encendiendo " + n + "…"
		case ActionStop:
			return "⏳ Apagando " + n + "…"
		}
		return "⏳ Reiniciando " + n + "…"
	case EventReady:
		return "✅ " + n + " ya está encendido."
	case EventStopped:
		if action == ActionStop {
			return "✅ " + n + " ya está apagado."
		}
		return "⚠️ " + n + " se apagó antes de estar listo."
	}
	return "❌ " + n + " se cerró con un fallo. Mira la consola en Colmena."
}

// panelTarget repinta el panel en el que se pulsó.
func (b *Bot) panelTarget(i interaction, v viewer, server string) drawer {
	return func(ctx context.Context, notice string) {
		ctx, cancel := context.WithTimeout(ctx, drawWithin)
		defer cancel()
		if err := b.redraw(ctx, i, v, server, notice); err != nil {
			b.log.Warn("actualizar un panel de Discord", "error", err)
		}
	}
}

// textTarget sustituye el mensaje (una confirmación o la respuesta a un aviso) por cómo va.
func (b *Bot) textTarget(i interaction) drawer {
	return func(ctx context.Context, notice string) {
		ctx, cancel := context.WithTimeout(ctx, drawWithin)
		defer cancel()
		b.edit(ctx, i, textReply(notice))
	}
}
