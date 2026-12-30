package discord

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// Pulsaciones. El custom_id viene de fuera: aquí se valida entero y lo único que hace es decir qué se pide; quién puede
// hacerlo se vuelve a preguntar en cada una, y las confirmaciones exigen un identificador único guardado en memoria.
//
//	p:<qué>:<servidor>                  botón del panel (p:sel, el menú)
//	p:pinyes:<servidor>:<nonce>         confirmar fijado
//	y:<stop|restart>:<servidor>:<nonce> confirmar apagado o reinicio
//	x:<servidor>[:<fijado>]             cancelar
//	n:<start|panel>:<servidor>          botón de un aviso

const confirmFor = 2 * time.Minute

type click struct {
	kind, what, server string
	panel              string // en cancelar (x), el mensaje fijado desde el que se pidió confirmar
	nonce              string // identificador único de la confirmación pendiente
}

func parseClick(id string, values []string) (click, bool) {
	if len(id) > maxCustomID {
		return click{}, false
	}
	p := strings.Split(id, ":")
	var c click
	c.kind = p[0]
	switch {
	case id == "p:sel":
		if len(values) != 1 {
			return click{}, false
		}
		c.what, c.server = "sel", values[0]
	case c.kind == "p" && len(p) == 3:
		c.what, c.server = p[1], p[2]
		switch c.what {
		case "start", "stop", "restart", "players", "refresh", "pin", "alerts":
		default:
			return click{}, false
		}
	case c.kind == "p" && len(p) == 4 && p[1] == "pinyes":
		c.what, c.server, c.nonce = p[1], p[2], p[3]
		if !safeID(c.nonce) {
			return click{}, false
		}
	case c.kind == "y" && len(p) == 4 && (p[1] == "stop" || p[1] == "restart"):
		c.what, c.server, c.nonce = p[1], p[2], p[3]
		if !safeID(c.nonce) {
			return click{}, false
		}
	case c.kind == "x" && (len(p) == 2 || len(p) == 3):
		c.server = p[1]
		if len(p) == 3 {
			if !safeID(p[2]) {
				return click{}, false
			}
			c.panel = p[2]
		}
	case c.kind == "n" && len(p) == 3 && (p[1] == "start" || p[1] == "panel"):
		c.what, c.server = p[1], p[2]
	default:
		return click{}, false
	}
	return c, safeID(c.server)
}

// component atiende una pulsación: la admite primero (Discord da 3 s) y después actúa.
func (b *Bot) component(ctx context.Context, who discordUser, i interaction) {
	c, ok := parseClick(i.Data.CustomID, i.Data.Values)
	if !ok || !safeID(i.Message.ID) {
		return
	}
	private := i.Message.Flags&ephemeral != 0
	answer := map[string]any{"type": answerDeferredUpdate}
	if c.kind == "n" {
		answer = map[string]any{"type": answerDeferred, "data": map[string]any{"flags": ephemeral}}
	} else if (c.kind == "y" || c.kind == "x") && !private {
		return
	}
	callback := "/interactions/" + i.ID + "/" + url.PathEscape(i.Token) + "/callback"
	if err := b.request(ctx, "POST", callback, "admitir la pulsación", false, answer, nil); err != nil {
		b.log.Warn("contestar a Discord", "error", err)
		return
	}
	var err error
	if c.kind == "n" {
		err = b.alertClick(ctx, who, i, c)
		if err != nil {
			b.edit(ctx, i, textReply(b.explain("aviso", err)))
		}
		return
	}
	if err = b.panelClick(ctx, who, i, c, private); err != nil {
		b.tell(ctx, i, b.explain("panel", err))
	}
}

var errOldPanel = &Refusal{"Ese panel ya no vale. Abre el tuyo con /panel."}

// panelClick atiende un botón del panel o de su confirmación. Los errores se le dicen en privado a quien pulsó.
func (b *Bot) panelClick(ctx context.Context, who discordUser, i interaction, c click, private bool) error {
	var pin pinned
	if !private {
		var err error
		if pin, err = b.links.panel(ctx, i.Message.ID); err != nil {
			return err
		}
		if pin.Owner == "" {
			return errOldPanel
		}
	}
	account, _, err := b.account(ctx, who)
	if err != nil {
		return err
	}
	v := viewer{account: account, discordID: who.ID, guild: i.Member != nil}
	if !private {
		v = b.pinnedViewer(ctx, i.Message.ID, pin)
		if v.account == "" {
			_ = b.redraw(ctx, i, v, "", "")
			if c.what == "refresh" || c.what == "sel" {
				return nil
			}
			return errOldPanel
		}
	}

	switch {
	case c.what == "alerts":
		if err := b.toggleAlerts(ctx, i, who); err != nil {
			return err
		}
		if private {
			return b.redraw(ctx, i, v, c.server, "")
		}
		return nil
	case c.kind == "x" && c.panel != "":
		b.edit(ctx, i, textReply("Cancelado."))
		return nil
	case c.kind == "x", private && c.what == "refresh":
		return b.redraw(ctx, i, v, c.server, "")
	case !private && c.what == "refresh" && who.ID == pin.Owner:
		return b.redraw(ctx, i, v, c.server, "")
	}

	// Todo lo demás pide que quien pulsa vea el servidor; si no, contesta como si no existiera.
	list, err := b.visible(ctx, account)
	if err != nil {
		return err
	}
	at := byID(list, c.server)
	if at < 0 {
		return errNoServer
	}
	s := list[at]
	// En un panel fijado lo pintado lo lee todo el canal: no se toca un servidor que quien lo fijó no ve.
	if !private && !b.shows(ctx, v, s.ID) {
		return errNoServer
	}
	switch c.what {
	case "sel", "refresh":
		return b.redraw(ctx, i, v, s.ID, "")
	case "players":
		if err := b.panel.Permit(ctx, account, s.ID, NeedPlayers); err != nil {
			return err
		}
		b.tell(ctx, i, b.playersText(ctx, account, []Server{s}))
		return nil
	case "pin", "pinyes":
		if !private || !v.guild {
			return errOldPanel
		}
		if c.what == "pinyes" {
			if _, ok := b.follow.takeConfirm(c.nonce, who.ID, account, "pin", s.ID); ok {
				return b.pin(ctx, i, v, s.ID)
			}
		}
		nonce := b.follow.saveConfirm(pendingConfirm{
			discordID: who.ID, account: account, action: "pin", server: s.ID, expires: time.Now().Add(confirmFor),
		})
		b.edit(ctx, i, embedReply(embed{Title: "📌 ¿Fijar en este canal?",
			Description: "Cualquiera de este canal verá tus servidores, su estado y su dirección (sin nombres de jugadores). Solo podrá usar los botones quien tenga permiso."},
			row(btn(styleSuccess, "📌 Fijar", "p:pinyes:"+s.ID+":"+nonce, false), btn(styleSecondary, "Volver", "x:"+s.ID, false))))
		return nil
	}

	if err := b.panel.Permit(ctx, account, s.ID, NeedPower); err != nil {
		return err
	}
	action := Action(c.what)
	panel := ""
	if !private {
		panel = i.Message.ID
		b.follow.remember(panel, i)
	}
	players := -1
	if b.panel.Permit(ctx, account, s.ID, NeedPlayers) == nil {
		players = len(s.Players)
	}
	// Apagar y reiniciar se confirman con un identificador único en memoria, y otra vez si caducó o entró más gente.
	if action != ActionStart {
		if c.kind == "p" {
			nonce := b.follow.saveConfirm(pendingConfirm{
				discordID: who.ID, account: account, action: string(action), server: s.ID,
				panel: panel, players: players, expires: time.Now().Add(confirmFor),
			})
			m := confirm(s, action, players, panel, nonce)
			if !private {
				_, err := b.followUp(ctx, i, m, true)
				return err
			}
			b.edit(ctx, i, m)
			return nil
		}
		pend, ok := b.follow.takeConfirm(c.nonce, who.ID, account, string(action), s.ID)
		morePlayers := players > 0 && players > max(pend.players, 0)
		if !ok || morePlayers {
			reusePanel := ""
			if ok {
				reusePanel = pend.panel
			}
			nonce := b.follow.saveConfirm(pendingConfirm{
				discordID: who.ID, account: account, action: string(action), server: s.ID,
				panel: reusePanel, players: players, expires: time.Now().Add(confirmFor),
			})
			b.edit(ctx, i, confirm(s, action, players, reusePanel, nonce))
			return nil
		}
		panel = pend.panel
	}

	var shown []drawer
	switch {
	case !private || panel == "": // en el propio panel
		shown = append(shown, b.panelTarget(i, v, s.ID))
	default: // confirmado desde un fijado: la confirmación y, si aún se puede, el propio panel
		shown = append(shown, b.textTarget(i, who.ID, account, s.ID))
		if pinnedClick, ok := b.follow.recall(panel); ok {
			if p, err := b.links.panel(ctx, panel); err == nil && p.Owner != "" {
				if pv := b.pinnedViewer(ctx, panel, p); b.shows(ctx, pv, s.ID) {
					shown = append(shown, b.panelTarget(pinnedClick, pv, s.ID))
				}
			}
		}
	}
	return b.power(ctx, account, s, action, shown)
}

// shows dice si ese panel enseña ese servidor. Sin cuenta ya no enseña ninguno.
func (b *Bot) shows(ctx context.Context, v viewer, server string) bool {
	return v.account != "" && b.panel.Permit(ctx, v.account, server, NeedView) == nil
}

// pinnedViewer es con lo que se pinta un panel fijado: exactamente el vínculo con el que se fijó. Si cambió o ya no
// existe, no enseña nada.
func (b *Bot) pinnedViewer(ctx context.Context, messageID string, pin pinned) viewer {
	empty := viewer{discordID: pin.Owner, panelID: messageID, shared: true}
	if pin.Owner == "" || pin.Account == "" || pin.LinkedAt.IsZero() {
		return empty
	}
	if !b.links.stillLinked(ctx, pin.Owner, pin.Account, pin.LinkedAt) {
		return empty
	}
	if _, err := b.panel.AccountName(ctx, pin.Account); err != nil {
		return empty
	}
	return viewer{account: pin.Account, discordID: pin.Owner, panelID: messageID, shared: true}
}

func (b *Bot) redraw(ctx context.Context, i interaction, v viewer, selected, notice string) error {
	if v.shared && v.account == "" {
		b.edit(ctx, i, embedReply(embed{Title: "🐝 Colmena", Description: "Este panel ya no está disponible. Abre el tuyo con /panel."}))
		return nil
	}
	m, err := b.render(ctx, v, selected, notice)
	if err != nil {
		return err
	}
	b.edit(ctx, i, m)
	return nil
}

func (b *Bot) pin(ctx context.Context, i interaction, v viewer, selected string) error {
	shared := viewer{account: v.account, discordID: v.discordID, shared: true}
	m, err := b.render(ctx, shared, selected, "")
	if err != nil {
		return err
	}
	id, err := b.followUp(ctx, i, m, false)
	if err != nil {
		return err
	}
	if !safeID(id) {
		return &Refusal{"Discord no confirmó el panel fijado. Vuelve a probar."}
	}
	if err := b.links.addPanel(ctx, id, v.discordID, v.account); err != nil {
		return err
	}
	return b.redraw(ctx, i, v, selected, "📌 Fijado en este canal.")
}

func confirm(s Server, action Action, players int, panel, nonce string) reply {
	verb, style := "apagar", styleDanger
	if action == ActionRestart {
		verb = "reiniciar"
	}
	e := embed{Title: "¿Seguro que quieres " + verb + " " + clip(escape(s.Name), 200) + "?",
		Description: "Si hay alguien jugando, se desconectará."}
	yes := "Sí, " + verb
	if players > 0 {
		names := make([]string, len(s.Players))
		for i, p := range s.Players {
			names[i] = escape(p)
		}
		word := "jugadores"
		if players == 1 {
			word = "jugador"
		}
		e.Description = fmt.Sprintf("⚠️ **Hay %d %s dentro:** %s\nSe van a desconectar.", players, word, clip(strings.Join(names, ", "), 500))
		yes = strings.ToUpper(verb[:1]) + verb[1:] + " de todos modos"
	}
	cancel := "x:" + s.ID
	if panel != "" {
		cancel += ":" + panel
	}
	id := fmt.Sprintf("y:%s:%s:%s", action, s.ID, nonce)
	return embedReply(e, row(btn(style, yes, id, false), btn(styleSecondary, "Cancelar", cancel, false)))
}
