package discord

import (
	"context"
	"crypto/rand"
	"fmt"
	"maps"
	"slices"
	"strings"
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

// drawer vuelve a pintar un mensaje con una línea, en su idioma, sobre cómo va lo pedido.
type drawer struct {
	lang lang
	draw func(ctx context.Context, notice string)
}

// following es un mensaje pendiente de una acción.
type following struct {
	server string
	name   string
	action Action
	drawer
	got     EventKind // llegó antes de estar listo para pintar
	armed   bool
	expires time.Time
}

type savedClick struct {
	i       interaction
	expires time.Time
}

type pendingConfirm struct {
	discordID string
	account   string
	action    string
	server    string
	panel     string
	players   int
	expires   time.Time
}

type follow struct {
	mu       sync.Mutex
	list     []*following
	clock    map[string]savedClick     // última pulsación en cada panel fijado
	confirms map[string]pendingConfirm // confirmaciones pendientes de un solo uso
	moves    map[string]*moves         // entradas y salidas sin avisar, por servidor
	sent     map[string][]time.Time
	dms      map[string]string // canal directo de cada persona
	draws    chan struct{}     // límite de repintados simultáneos desde settle
}

func newFollow() follow {
	return follow{
		clock:    map[string]savedClick{},
		confirms: map[string]pendingConfirm{},
		moves:    map[string]*moves{},
		sent:     map[string][]time.Time{},
		dms:      map[string]string{},
		draws:    make(chan struct{}, maxConcurrent),
	}
}

func (f *follow) saveConfirm(p pendingConfirm) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	now := time.Now()
	maps.DeleteFunc(f.confirms, func(_ string, c pendingConfirm) bool { return now.After(c.expires) })
	for len(f.confirms) >= maxFollow {
		oldest := slices.MinFunc(slices.Collect(maps.Keys(f.confirms)), func(a, b string) int {
			return f.confirms[a].expires.Compare(f.confirms[b].expires)
		})
		delete(f.confirms, oldest)
	}
	nonce := strings.ToLower(rand.Text()[:16])
	f.confirms[nonce] = p
	return nonce
}

func (f *follow) takeConfirm(nonce, discordID, account, action, server string) (pendingConfirm, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p, ok := f.confirms[nonce]
	if !ok {
		return pendingConfirm{}, false
	}
	if time.Now().After(p.expires) {
		delete(f.confirms, nonce)
		return pendingConfirm{}, false
	}
	if p.discordID != discordID || p.account != account || p.action != action || p.server != server {
		return pendingConfirm{}, false
	}
	delete(f.confirms, nonce)
	return p, true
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
		select {
		case b.follow.draws <- struct{}{}:
			b.handles.Go(func() {
				defer func() { <-b.follow.draws }()
				w.draw(ctx, outcome(w.lang, w.name, w.action, e.Kind))
			})
		case <-ctx.Done():
			return
		default:
			b.log.Warn("demasiados paneles de Discord actualizándose a la vez; se descarta uno")
		}
	}
}

// power hace la acción y deja cada mensaje siguiendo cómo acaba.
func (b *Bot) power(ctx context.Context, account string, s Server, action Action, shown []drawer) error {
	list := make([]*following, len(shown))
	for i, draw := range shown {
		list[i] = &following{server: s.ID, name: s.Name, action: action, drawer: draw, expires: time.Now().Add(tokenLife)}
		b.follow.add(list[i]) // antes de actuar: el suceso puede llegar enseguida
	}
	if err := b.panel.Power(ctx, account, s.ID, action); err != nil {
		for _, w := range list {
			b.follow.drop(w)
		}
		return err
	}
	for _, w := range list {
		w.draw(ctx, outcome(w.lang, s.Name, action, ""))
		b.follow.mu.Lock()
		got := w.got
		if got != "" {
			b.follow.list = slices.DeleteFunc(b.follow.list, func(x *following) bool { return x == w })
		} else {
			w.armed = true
		}
		b.follow.mu.Unlock()
		if got != "" {
			w.draw(ctx, outcome(w.lang, s.Name, action, got))
		}
	}
	return nil
}

func outcome(l lang, name string, action Action, done EventKind) string {
	text := l.pick("❌ %s se cerró con un fallo. Mira la consola en Colmena.", "❌ %s crashed. Check the console in Colmena.")
	switch done {
	case "":
		switch action {
		case ActionStart:
			text = l.pick("⏳ Encendiendo %s…", "⏳ Starting %s…")
		case ActionStop:
			text = l.pick("⏳ Apagando %s…", "⏳ Stopping %s…")
		default:
			text = l.pick("⏳ Reiniciando %s…", "⏳ Restarting %s…")
		}
	case EventReady:
		text = l.pick("✅ %s ya está encendido.", "✅ %s is now running.")
	case EventStopped:
		text = l.pick("⚠️ %s se apagó antes de estar listo.", "⚠️ %s stopped before it was ready.")
		if action == ActionStop {
			text = l.pick("✅ %s ya está apagado.", "✅ %s is now stopped.")
		}
	}
	return fmt.Sprintf(text, "**"+clip(escape(name), 200)+"**")
}

// panelTarget repinta el panel en el que se pulsó, comprobando de nuevo vínculo y permisos.
func (b *Bot) panelTarget(i interaction, v viewer, server string) drawer {
	return drawer{v.lang, func(ctx context.Context, notice string) {
		ctx, cancel := context.WithTimeout(ctx, drawWithin)
		defer cancel()
		cur := v
		if v.shared {
			pin, err := b.links.panel(ctx, v.panelID)
			if err != nil {
				b.log.Warn("actualizar un panel de Discord", "error", err)
				return
			}
			cur = b.pinnedViewer(ctx, v.panelID, pin)
			if cur.account == "" {
				_ = b.redraw(ctx, i, cur, "", "")
				return
			}
		} else {
			account, _, err := b.account(ctx, discordUser{ID: v.discordID})
			if err != nil || account != v.account {
				b.edit(ctx, i, textReply(v.lang.pick("Tu sesión en Colmena cambió. Abre un panel nuevo con /panel.",
					"Your Colmena session changed. Open a new panel with /panel.")))
				return
			}
		}
		sel := server
		if b.panel.Permit(ctx, cur.account, server, NeedView) != nil {
			sel, notice = "", ""
		}
		if err := b.redraw(ctx, i, cur, sel, notice); err != nil {
			b.log.Warn("actualizar un panel de Discord", "error", err)
		}
	}}
}

// textTarget sustituye el mensaje (una confirmación o la respuesta a un aviso) por cómo va,
// siempre que esa cuenta siga vinculada y pudiendo ver el servidor.
func (b *Bot) textTarget(i interaction, l lang, discordID, account, server string) drawer {
	return drawer{l, func(ctx context.Context, notice string) {
		ctx, cancel := context.WithTimeout(ctx, drawWithin)
		defer cancel()
		cur, _, err := b.account(ctx, discordUser{ID: discordID})
		if err != nil || cur != account || b.panel.Permit(ctx, account, server, NeedView) != nil {
			return
		}
		b.edit(ctx, i, textReply(notice))
	}}
}
