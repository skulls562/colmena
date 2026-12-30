package discord

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Pulsaciones. El custom_id viene de fuera: aquí se valida entero y lo único que hace es decir qué se pide; quién puede
// hacerlo se vuelve a preguntar en cada una.
//
//	p:<qué>:<servidor>                          botón del panel (p:sel, el menú)
//	y:<stop|restart>:<servidor>:<n>:<caduca>:<fijado|->  confirmar
//	x:<servidor>[:<fijado>]                     cancelar
//	n:<start|panel>:<servidor>                  botón de un aviso

const confirmFor = 2 * time.Minute

type click struct {
	kind, what, server string
	panel              string // el mensaje fijado desde el que se pidió confirmar
	players            int    // cuántos había al preguntar; -1, quien pregunta no puede verlo
	expires            int64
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
		case "start", "stop", "restart", "players", "refresh", "pin", "pinyes", "alerts":
		default:
			return click{}, false
		}
	case c.kind == "y" && len(p) == 6 && (p[1] == "stop" || p[1] == "restart"):
		c.what, c.server = p[1], p[2]
		var err1, err2 error
		c.players, err1 = strconv.Atoi(p[3])
		c.expires, err2 = strconv.ParseInt(p[4], 10, 64)
		if err1 != nil || err2 != nil || (p[5] != "-" && !safeID(p[5])) {
			return click{}, false
		}
		if p[5] != "-" {
			c.panel = p[5]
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
	owner := ""
	if !private {
		var err error
		if owner, err = b.links.PanelOwner(ctx, i.Message.ID); err != nil {
			return err
		}
		if owner == "" {
			return errOldPanel
		}
	}
	account, _, err := b.account(ctx, who)
	if err != nil {
		return err
	}
	v := viewer{account: account, discordID: who.ID, guild: i.Member != nil}
	if owner != "" {
		v = b.pinnedViewer(ctx, owner)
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
	case !private && c.what == "refresh" && who.ID == owner:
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
		if c.what == "pin" {
			b.edit(ctx, i, embedReply(embed{Title: "📌 ¿Fijar en este canal?",
				Description: "Cualquiera de este canal verá tus servidores, su estado y su dirección (sin nombres de jugadores). Solo podrá usar los botones quien tenga permiso."},
				row(btn(styleSuccess, "📌 Fijar", "p:pinyes:"+s.ID, false), btn(styleSecondary, "Volver", "x:"+s.ID, false))))
			return nil
		}
		return b.pin(ctx, i, v, s.ID)
	}

	if err := b.panel.Permit(ctx, account, s.ID, NeedPower); err != nil {
		return err
	}
	action := Action(c.what)
	panel := c.panel
	if !private {
		panel = i.Message.ID
		b.follow.remember(panel, i)
	}
	players := -1
	if b.panel.Permit(ctx, account, s.ID, NeedPlayers) == nil {
		players = len(s.Players)
	}
	// Apagar y reiniciar se confirman, y otra vez si la confirmación caducó o entró más gente.
	stale := c.kind == "y" && (time.Now().Unix() > c.expires || (c.players >= 0 && players > c.players))
	if action != ActionStart && (c.kind == "p" || stale) {
		m := confirm(s, action, players, panel)
		if c.kind == "p" && !private {
			_, err := b.followUp(ctx, i, m, true)
			return err
		}
		b.edit(ctx, i, m)
		return nil
	}

	var shown []drawer
	switch {
	case !private || panel == "": // en el propio panel
		shown = append(shown, b.panelTarget(i, v, s.ID))
	default: // confirmado desde un fijado: la confirmación y, si aún se puede, el propio panel
		shown = append(shown, b.textTarget(i))
		if pinnedClick, ok := b.follow.recall(panel); ok {
			if owner, err := b.links.PanelOwner(ctx, panel); err == nil && owner != "" {
				if pv := b.pinnedViewer(ctx, owner); b.shows(ctx, pv, s.ID) {
					shown = append(shown, b.panelTarget(pinnedClick, pv, s.ID))
				}
			}
		}
	}
	return b.power(ctx, account, s, action, shown)
}

// shows dice si ese panel enseña ese servidor. Sin cuenta ya no enseña ninguno, y repintarlo no nombra nada.
func (b *Bot) shows(ctx context.Context, v viewer, server string) bool {
	return v.account == "" || b.panel.Permit(ctx, v.account, server, NeedView) == nil
}

// pinnedViewer es con lo que se pinta un panel fijado: la cuenta de quien lo fijó, leída ahora. Si ya no la tiene, nada.
func (b *Bot) pinnedViewer(ctx context.Context, owner string) viewer {
	account, _, err := b.account(ctx, discordUser{ID: owner})
	if err != nil {
		account = ""
	}
	return viewer{account: account, discordID: owner, shared: true}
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
	if err := b.links.AddPanel(ctx, id, v.discordID); err != nil {
		return err
	}
	return b.redraw(ctx, i, v, selected, "📌 Fijado en este canal.")
}

func confirm(s Server, action Action, players int, panel string) reply {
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
	to, cancel := "-", "x:"+s.ID
	if panel != "" {
		to, cancel = panel, cancel+":"+panel
	}
	id := fmt.Sprintf("y:%s:%s:%d:%d:%s", action, s.ID, players, time.Now().Add(confirmFor).Unix(), to)
	return embedReply(e, row(btn(style, yes, id, false), btn(styleSecondary, "Cancelar", cancel, false)))
}
