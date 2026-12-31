package discord

import (
	"context"
	"slices"
	"strings"
	"time"
)

// Avisos por mensaje directo, apagados hasta que cada persona los pide. A quién y qué se decide al mandar.
// https://docs.discord.com/developers/resources/user#create-dm

const (
	alertGap    = time.Minute // entre dos avisos de lo mismo; se va doblando
	maxAlertGap = time.Hour
	// maxPerPerson frena el total que recibe alguien, de todos los servidores juntos.
	maxPerPerson = 20
	personWindow = 10 * time.Minute
	maxMoves     = 20
)

// alert es un aviso por mandar; con kind vacío, las entradas y salidas juntadas.
type alert struct {
	server string
	kind   EventKind
}

type moves struct{ joined, left []string }

// watchEvents atiende los sucesos: encola los avisos y actualiza lo que se sigue.
func (b *Bot) watchEvents(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case e := <-b.events:
			b.queue(e)
			b.settle(ctx, e)
		}
	}
}

func (b *Bot) queue(e Event) {
	if !safeID(e.Server) {
		return
	}
	a := alert{e.Server, e.Kind}
	switch e.Kind {
	case EventReady, EventStopped, EventCrashed:
	case EventJoin, EventLeave:
		if e.Player == "" {
			return
		}
		a.kind = ""
		b.follow.mu.Lock()
		m := b.follow.moves[e.Server]
		if m == nil {
			if len(b.follow.moves) >= maxEvents {
				b.follow.mu.Unlock()
				b.log.Warn("demasiados avisos de jugadores pendientes; se descarta uno")
				return
			}
			m = &moves{}
			b.follow.moves[e.Server] = m
		}
		list := &m.joined
		if e.Kind == EventLeave {
			list = &m.left
		}
		if len(*list) < maxMoves && !slices.Contains(*list, e.Player) {
			*list = append(*list, e.Player)
		}
		b.follow.mu.Unlock()
	default:
		return
	}
	b.alerts.Do(string(a.kind)+"-"+a.server, func() {
		select {
		case b.outbox <- a:
		default:
			if a.kind == "" {
				b.follow.mu.Lock()
				delete(b.follow.moves, a.server)
				b.follow.mu.Unlock()
			}
			b.log.Warn("demasiados avisos de Discord a la vez; se descarta uno")
		}
	})
}

func (b *Bot) sendAlerts(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case a := <-b.outbox:
			if err := b.deliver(ctx, a); err != nil && ctx.Err() == nil {
				b.log.Warn("mandar avisos de Discord", "error", err)
			}
		}
	}
}

func (b *Bot) takeMoves(server string) moves {
	b.follow.mu.Lock()
	defer b.follow.mu.Unlock()
	m := b.follow.moves[server]
	delete(b.follow.moves, server)
	if m == nil {
		return moves{}
	}
	return *m
}

func names(list []string) string {
	out := make([]string, len(list))
	for i, p := range list {
		out[i] = escape(p)
	}
	return strings.Join(out, ", ")
}

func alertText(l lang, name string, kind EventKind, m moves) string {
	n := "**" + clip(escape(name), 200) + "**"
	switch kind {
	case EventReady:
		return "🟢 " + n + l.pick(" está encendido y listo.", " is up and ready.")
	case EventStopped:
		return "⚪ " + n + l.pick(" se apagó.", " stopped.")
	case EventCrashed:
		return "🔴 " + n + l.pick(" se cerró con un fallo.", " crashed.")
	}
	lines := []string{n}
	if len(m.joined) > 0 {
		lines = append(lines, l.pick("➡️ Entró: ", "➡️ Joined: ")+clip(names(m.joined), 1000))
	}
	if len(m.left) > 0 {
		lines = append(lines, l.pick("⬅️ Salió: ", "⬅️ Left: ")+clip(names(m.left), 1000))
	}
	return strings.Join(lines, "\n")
}

// deliver manda un aviso a quien lo pidió y puede ver ese servidor ahora mismo.
func (b *Bot) deliver(ctx context.Context, a alert) error {
	var m moves
	need := NeedView
	if a.kind == "" {
		if m = b.takeMoves(a.server); len(m.joined)+len(m.left) == 0 {
			return nil
		}
		need = NeedPlayers
	}
	people, err := b.links.Subscribers(ctx)
	if err != nil || len(people) == 0 {
		return err
	}
	all, err := b.panel.Servers(ctx)
	if err != nil {
		return err
	}
	at := byID(all, a.server)
	if at < 0 {
		return nil // lo borraron mientras tanto
	}
	for _, p := range people {
		if !b.links.stillSubscribed(ctx, p.DiscordID, p.AccountID) {
			continue
		}
		if _, err := b.panel.AccountName(ctx, p.AccountID); err != nil {
			continue
		}
		if b.panel.Permit(ctx, p.AccountID, a.server, need) != nil || !b.allowAlert(p.DiscordID) {
			continue
		}
		l := langOf(string(p.Lang))
		var buttons []component
		if (a.kind == EventStopped || a.kind == EventCrashed) && b.panel.Permit(ctx, p.AccountID, a.server, NeedPower) == nil {
			buttons = append(buttons, btn(styleSuccess, l.pick("Encender de nuevo", "Start again"), "n:start:"+a.server, false))
		}
		buttons = append(buttons, btn(styleSecondary, l.pick("🎛️ Abrir panel", "🎛️ Open panel"), "n:panel:"+a.server, false))
		dmCtx, cancel := context.WithTimeout(ctx, drawWithin)
		err := b.dm(dmCtx, p.DiscordID, embedReply(embed{Description: alertText(l, all[at].Name, a.kind, m)}, row(buttons...)))
		cancel()
		if err != nil {
			b.log.Warn("mandar un aviso de Discord", "error", err)
		}
	}
	return nil
}

func (b *Bot) allowAlert(person string) bool {
	b.follow.mu.Lock()
	defer b.follow.mu.Unlock()
	now := time.Now()
	for id, times := range b.follow.sent {
		times = slices.DeleteFunc(times, func(t time.Time) bool { return now.Sub(t) > personWindow })
		if len(times) == 0 {
			delete(b.follow.sent, id)
		} else {
			b.follow.sent[id] = times
		}
	}
	list := b.follow.sent[person]
	if len(list) >= maxPerPerson {
		return false
	}
	b.follow.sent[person] = append(list, now)
	return true
}

// dm escribe por mensaje directo a una persona.
func (b *Bot) dm(ctx context.Context, person string, m reply) error {
	if !safeID(person) {
		return &Refusal{Message: "esa persona de Discord no vale"}
	}
	m.AllowedMentions = noMentions
	b.follow.mu.Lock()
	channel := b.follow.dms[person]
	b.follow.mu.Unlock()
	if channel == "" {
		id, err := b.out.openDM(ctx, person)
		if err != nil {
			return err
		}
		if !safeID(id) {
			return &Refusal{Message: "Discord no abrió el mensaje directo"}
		}
		channel = id
		b.follow.mu.Lock()
		if len(b.follow.dms) >= maxFollow {
			clear(b.follow.dms)
		}
		b.follow.dms[person] = channel
		b.follow.mu.Unlock()
	}
	return b.out.send(ctx, channel, m)
}

// toggleAlerts activa o quita los avisos de quien pulsa. Al activarlos le escribe: así se sabe que Discord le deja.
func (b *Bot) toggleAlerts(ctx context.Context, i interaction, who discordUser) error {
	l := i.lang()
	if b.links.AlertsOn(ctx, who.ID) {
		if err := b.links.SetAlerts(ctx, who.ID, false); err != nil {
			return err
		}
		b.tell(ctx, i, l.pick("Avisos desactivados.", "Alerts turned off."))
		return nil
	}
	if !b.allowAlert(who.ID) {
		return &Refusal{"Has cambiado los avisos demasiadas veces seguidas. Espera unos minutos.",
			"You changed alerts too many times in a row. Wait a few minutes."}
	}
	hello := embedReply(embed{Description: l.pick("Avisos activados. Te escribiré aquí cuando un servidor tuyo se encienda, se apague o falle, y cuando entre o salga gente.",
		"Alerts turned on. I'll message you here when one of your servers starts, stops or crashes, and when people join or leave.")})
	if err := b.dm(ctx, who.ID, hello); err != nil {
		b.log.Warn("mandar un mensaje directo de Discord", "error", err)
		return &Refusal{"Discord no me deja escribirte por privado. Permite los mensajes directos de los miembros del servidor y vuelve a pulsar.",
			"Discord won't let me message you. Allow direct messages from server members and press again."}
	}
	if err := b.links.SetAlerts(ctx, who.ID, true); err != nil {
		return err
	}
	b.tell(ctx, i, l.pick("Avisos activados. Te llegan por mensaje directo.", "Alerts turned on. They arrive by direct message."))
	return nil
}

// alertClick atiende los botones de un aviso. La respuesta ya está admitida como privada.
func (b *Bot) alertClick(ctx context.Context, who discordUser, i interaction, c click) error {
	if c.what == "panel" {
		i.Member = nil // por mensaje directo no hay canal donde fijar
		b.edit(ctx, i, b.openPanel(ctx, who, i))
		return nil
	}
	account, _, err := b.account(ctx, who)
	if err != nil {
		return err
	}
	list, err := b.visible(ctx, account)
	if err != nil {
		return err
	}
	at := byID(list, c.server)
	if at < 0 {
		return errNoServer
	}
	if err := b.panel.Permit(ctx, account, c.server, NeedPower); err != nil {
		return err
	}
	return b.power(ctx, account, list[at], ActionStart, []drawer{b.textTarget(i, i.lang(), who.ID, account, c.server)})
}
