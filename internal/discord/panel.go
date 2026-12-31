package discord

import (
	"context"
	"fmt"
	"net"
	"slices"
	"strings"
	"unicode"
)

// El panel de control: un mensaje con un recuadro por servidor, un menú para elegir y botones para actuar sobre el elegido.

// viewer es para quién se pinta un panel. En uno fijado (shared) lo ve cualquiera del canal: se pinta con lo que puede
// ver quien lo fijó, sin nombres de jugadores, y cada botón vuelve a mirar los permisos de quien lo pulsa.
type viewer struct {
	account, discordID, panelID string
	shared, guild               bool
	lang                        lang
}

var stateIcons = map[string]string{"stopped": "⚪", "starting": "🟡", "running": "🟢", "stopping": "🟠", "crashed": "🔴"}

var stateNames = map[lang]map[string]string{
	spanish: {"stopped": "Apagado", "starting": "Encendiéndose", "running": "Encendido", "stopping": "Apagándose", "crashed": "Se cerró con un fallo"},
	english: {"stopped": "Stopped", "starting": "Starting", "running": "Running", "stopping": "Stopping", "crashed": "Crashed"},
}

func byID(list []Server, id string) int {
	return slices.IndexFunc(list, func(s Server) bool { return s.ID == id })
}

// window recorta la lista sin dejar fuera al elegido.
func window(list []Server, selected, size int) []Server {
	if len(list) <= size {
		return list
	}
	out := slices.Clone(list[:size])
	if selected >= size {
		out[size-1] = list[selected]
	}
	return out
}

// code prepara un texto para ir entre comillas de código, donde no vale escapar.
func code(s string) string {
	return "`" + clip(strings.Map(func(r rune) rune {
		if r == '`' || unicode.IsControl(r) {
			return -1
		}
		return r
	}, s), maxChoice) + "`"
}

func (b *Bot) card(ctx context.Context, v viewer, s Server) string {
	l := v.lang
	// El cero de lang (un panel fijado antes de guardar el idioma) es español.
	state := stateNames[langOf(string(l))][s.State]
	if state == "" {
		state = clip(escape(s.State), 100)
	}
	lines := []string{state}
	d, err := b.panel.Details(ctx, v.account, s.ID) // no todos los servidores tienen más que contar
	if err != nil {
		d = Details{}
	}
	if what := strings.TrimSpace(d.Software + " " + d.MCVersion); what != "" {
		lines = append(lines, clip(escape(what), 100))
	}
	if s.State == "running" && b.panel.Permit(ctx, v.account, s.ID, NeedPlayers) == nil {
		line := fmt.Sprintf(l.pick("%d conectados", "%d online"), len(s.Players))
		if n := len(s.Players); n == 1 {
			line = l.pick("1 conectado", "1 online")
		}
		if d.PlayersMax > 0 {
			line = fmt.Sprintf(l.pick("%d / %d conectados", "%d / %d online"), len(s.Players), d.PlayersMax)
		}
		if len(s.Players) > 0 && !v.shared {
			names := make([]string, len(s.Players))
			for i, p := range s.Players {
				names[i] = escape(p)
			}
			line += ": " + clip(strings.Join(names, ", "), 300)
		}
		lines = append(lines, line)
	}
	lines = append(lines, addressLines(l, d)...)
	if s.State == "running" {
		if !d.StartedAt.IsZero() {
			lines = append(lines, fmt.Sprintf(l.pick("En marcha desde <t:%d:R>", "Up since <t:%d:R>"), d.StartedAt.Unix()))
		}
		var health []string
		if d.RAMMB > 0 && d.RAMMaxMB > 0 {
			health = append(health, fmt.Sprintf(l.pick("Memoria %.1f / %.1f GB", "Memory %.1f / %.1f GB"), float64(d.RAMMB)/1024, float64(d.RAMMaxMB)/1024))
		}
		if d.TPS != nil {
			health = append(health, fmt.Sprintf("%.0f TPS", *d.TPS))
		}
		if len(health) > 0 {
			lines = append(lines, strings.Join(health, " · "))
		}
	}
	return strings.Join(lines, "\n")
}

// addressLines dice para quién sirve cada dirección; la de fuera va primero.
func addressLines(l lang, d Details) []string {
	var out []string
	if d.Address != "" {
		out = append(out, l.pick("Para tus amigos: ", "For your friends: ")+code(d.Address))
	}
	if d.LocalAddress != "" {
		label := l.pick("En tu red: ", "On your network: ")
		host, _, err := net.SplitHostPort(d.LocalAddress)
		if ip := net.ParseIP(host); err == nil && (strings.EqualFold(host, "localhost") || ip.IsLoopback()) {
			label = l.pick("En este equipo: ", "On this computer: ")
		}
		out = append(out, label+code(d.LocalAddress))
	}
	return out
}

// render pinta el panel tal como está ahora. notice es una línea sobre lo último que se pidió.
func (b *Bot) render(ctx context.Context, v viewer, selected, notice string) (reply, error) {
	list, err := b.visible(ctx, v.account)
	if err != nil {
		return reply{}, err
	}
	l := v.lang
	e := embed{Title: "Colmena", Description: notice}
	if len(list) == 0 {
		e.Description = strings.TrimSpace(notice + l.pick("\nNo tienes ningún servidor.", "\nYou don't have any servers."))
		return embedReply(e), nil
	}
	at := max(byID(list, selected), 0)
	chosen := list[at]

	total := len([]rune(e.Title + e.Description))
	for _, s := range window(list, at, maxFields) {
		name := stateIcons[s.State] + " " + clip(escape(s.Name), 200)
		if s.ID == chosen.ID && len(list) > 1 {
			name = "▶ " + name
		}
		f := field{name, b.card(ctx, v, s)}
		if total += len([]rune(f.Name + f.Value)); total > maxEmbedText {
			break
		}
		e.Fields = append(e.Fields, f)
	}
	if hidden := len(list) - len(e.Fields); hidden > 0 {
		e.Fields = append(e.Fields, field{"…", fmt.Sprintf(l.pick("y %d más: elígelos en el menú", "and %d more: pick them from the menu"), hidden)})
	}

	menu := component{Type: componentSelect, CustomID: "p:sel", Placeholder: l.pick("Elige un servidor", "Pick a server")}
	for _, s := range window(list, at, maxOptions) {
		label := clip(strings.TrimSpace(strings.NewReplacer("\r", " ", "\n", " ").Replace(s.Name)), maxChoice)
		if label == "" {
			label = s.ID
		}
		menu.Options = append(menu.Options, selectOption{label, s.ID, s.ID == chosen.ID})
	}

	// En un panel fijado los botones solo siguen el estado: el permiso se mira al pulsar.
	power := v.shared || b.panel.Permit(ctx, v.account, chosen.ID, NeedPower) == nil
	people := v.shared || b.panel.Permit(ctx, v.account, chosen.ID, NeedPlayers) == nil
	state, id := chosen.State, chosen.ID
	actions := row(
		btn(styleSuccess, l.pick("Encender", "Start"), "p:start:"+id, !power || (state != "stopped" && state != "crashed")),
		btn(styleDanger, l.pick("Apagar", "Stop"), "p:stop:"+id, !power || (state != "running" && state != "starting")),
		btn(styleSecondary, l.pick("Reiniciar", "Restart"), "p:restart:"+id, !power || state != "running"),
	)
	alerts := l.pick("Avisos", "Alerts")
	if !v.shared {
		alerts = l.pick("Activar avisos", "Turn alerts on")
		if b.links.AlertsOn(ctx, v.discordID) {
			alerts = l.pick("Desactivar avisos", "Turn alerts off")
		}
	}
	more := row(
		btn(styleSecondary, l.pick("Jugadores", "Players"), "p:players:"+id, !people || state != "running"),
		btn(styleSecondary, l.pick("Actualizar", "Refresh"), "p:refresh:"+id, false),
		btn(styleSecondary, alerts, "p:alerts:"+id, false),
	)
	if !v.shared && v.guild {
		more.Components = append(more.Components, btn(styleSecondary, l.pick("Fijar", "Pin"), "p:pin:"+id, false))
	}
	return embedReply(e, row(menu), actions, more), nil
}

// openPanel es el panel nuevo de quien escribe /panel o pulsa «Abrir panel».
func (b *Bot) openPanel(ctx context.Context, who discordUser, i interaction) reply {
	account, _, err := b.account(ctx, who)
	if err != nil {
		return textReply(b.explain(i.lang(), "panel", err))
	}
	v := viewer{account: account, discordID: who.ID, guild: i.Member != nil, lang: i.lang()}
	selected := ""
	if c, ok := parseClick(i.Data.CustomID, nil); ok {
		selected = c.server
	}
	m, err := b.render(ctx, v, selected, "")
	if err != nil {
		return textReply(b.explain(i.lang(), "panel", err))
	}
	return m
}
