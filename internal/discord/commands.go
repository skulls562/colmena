package discord

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/skulls562/colmena/internal/discord/hublink"
)

// Órdenes de barra: https://docs.discord.com/developers/interactions/application-commands

const (
	kindCommand      = 2
	kindComponent    = 3
	kindAutocomplete = 4

	answerDeferred = 5
	answerChoices  = 8
	ephemeral      = 64 // solo lo ve quien escribió la orden

	optionString = 3

	maxChoices          = 25
	maxChoice           = 100
	maxContent          = 2000
	maxInteractionToken = 512

	commandTimeout = 30 * time.Second
)

type option struct {
	Type         int    `json:"type"`
	Name         string `json:"name"`
	Description  string `json:"description"`
	Required     bool   `json:"required,omitempty"`
	Autocomplete bool   `json:"autocomplete,omitempty"`

	Localized map[string]string `json:"description_localizations,omitempty"`
}

type definition struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Options     []option `json:"options,omitempty"`

	Localized map[string]string `json:"description_localizations,omitempty"`
	// Contexts: servidores de Discord (0) y mensajes directos con el bot (1).
	Contexts     []int `json:"contexts"`
	Integrations []int `json:"integration_types"`
}

// inEnglish es la descripción que Discord enseña a quien lo usa en inglés.
func inEnglish(text string) map[string]string {
	return map[string]string{"en-US": text, "en-GB": text}
}

func definitions() []definition {
	server := func(required bool) []option {
		return []option{{Type: optionString, Name: "servidor", Description: "Nombre del servidor",
			Localized: inEnglish("Server name"), Required: required, Autocomplete: true}}
	}
	list := []definition{
		{Name: "panel", Description: "Tu panel de control: estado y botones", Localized: inEnglish("Your control panel: status and buttons")},
		{Name: "estado", Description: "Cómo están tus servidores", Localized: inEnglish("How your servers are doing"), Options: server(false)},
		{Name: "jugadores", Description: "Quién está conectado", Localized: inEnglish("Who is online"), Options: server(false)},
		{Name: "encender", Description: "Enciende un servidor", Localized: inEnglish("Start a server"), Options: server(true)},
		{Name: "apagar", Description: "Apaga un servidor", Localized: inEnglish("Stop a server"), Options: server(true)},
		{Name: "vincular", Description: "Une tu Discord a tu cuenta de Colmena", Localized: inEnglish("Link your Discord to your Colmena account"), Options: []option{
			{Type: optionString, Name: "codigo", Description: "El código que te da Colmena en «Mi cuenta»", Localized: inEnglish("The code Colmena gives you under “My account”"), Required: true}}},
		{Name: "desvincular", Description: "Separa tu Discord de tu cuenta de Colmena", Localized: inEnglish("Unlink your Discord from your Colmena account")},
	}
	for i := range list {
		list[i].Contexts, list[i].Integrations = []int{0, 1}, []int{0}
	}
	return list
}

// register deja en Discord exactamente estas órdenes.
func (b *Bot) register(ctx context.Context, applicationID string) {
	err := b.out.register(ctx, applicationID, definitions())
	if err != nil {
		b.registerState.Store(0)
		b.log.Warn("registrar las órdenes de Discord", "error", err)
		b.setStatus(func(st *Status) { st.Problem = err.Error() })
		return
	}
	b.registerState.Store(2)
}

type discordUser struct {
	ID       string `json:"id"`
	Username string `json:"username"`
}

type commandOption struct {
	Name    string `json:"name"`
	Value   any    `json:"value"`
	Focused bool   `json:"focused"`
}

type interaction struct {
	ID            string `json:"id"`
	ApplicationID string `json:"application_id"`
	Type          int    `json:"type"`
	Token         string `json:"token"`
	// Locale es el idioma del Discord de quien pulsa o escribe.
	Locale string `json:"locale"`
	// Member llega si se escribe en un servidor de Discord y User, por mensaje directo.
	Member *struct {
		User discordUser `json:"user"`
	} `json:"member"`
	User *discordUser `json:"user"`
	// Message es el mensaje en el que se pulsó un botón o un menú.
	Message struct {
		ID    string `json:"id"`
		Flags int    `json:"flags"`
	} `json:"message"`
	Data struct {
		CustomID string          `json:"custom_id"`
		Values   []string        `json:"values"`
		Name     string          `json:"name"`
		Options  []commandOption `json:"options"`
	} `json:"data"`
}

func (i interaction) lang() lang { return langOf(i.Locale) }

func (i interaction) who() discordUser {
	if i.Member != nil {
		return i.Member.User
	}
	if i.User != nil {
		return *i.User
	}
	return discordUser{}
}

func (i interaction) option(name string) string {
	for _, o := range i.Data.Options {
		if o.Name == name {
			s, _ := o.Value.(string)
			return strings.TrimSpace(s)
		}
	}
	return ""
}

// safeID indica si un identificador de Discord cabe en una ruta sin cambiarla.
func safeID(id string) bool {
	return id != "" && len(id) <= 32 && !strings.ContainsFunc(id, func(r rune) bool {
		return (r < '0' || r > '9') && (r < 'a' || r > 'z')
	})
}

// safeToken evita rutas raras (como «..») o enormes al contestar una orden.
func safeToken(tok string) bool {
	if tok == "" || len(tok) > maxInteractionToken || tok == "." || tok == ".." {
		return false
	}
	return !strings.ContainsFunc(tok, func(r rune) bool {
		return (r < '0' || r > '9') && (r < 'A' || r > 'Z') && (r < 'a' || r > 'z') &&
			r != '-' && r != '_' && r != '.' && r != '='
	})
}

// handle contesta una orden. Primero la admite (Discord da 3 s) y solo si la admite actúa: así tampoco se repite.
func (b *Bot) handle(ctx context.Context, i interaction) {
	ctx, cancel := context.WithTimeout(ctx, commandTimeout)
	defer cancel()
	who := i.who()
	if !safeID(i.ID) || !safeID(i.ApplicationID) || !safeID(who.ID) || !safeToken(i.Token) {
		return
	}
	if i.Locale != "" {
		b.rememberLang(ctx, who.ID, i.lang())
	}
	switch i.Type {
	case kindComponent:
		b.component(ctx, who, i)
	case kindAutocomplete:
		if err := b.out.suggest(ctx, i, b.choices(ctx, who, i)); err != nil {
			b.log.Warn("contestar a Discord", "error", err)
		}
	case kindCommand:
		body := map[string]any{"type": answerDeferred, "data": map[string]any{"flags": ephemeral}}
		if err := b.out.admit(ctx, i, "admitir la orden", body); err != nil {
			b.log.Warn("contestar a Discord", "error", err)
			return
		}
		if i.Data.Name == "panel" {
			b.edit(ctx, i, b.openPanel(ctx, who, i))
			return
		}
		text, err := b.run(ctx, who, i)
		if err != nil {
			text = b.explain(i.lang(), i.Data.Name, err)
		}
		if err := b.out.edit(ctx, i, "contestar la orden", textReply(text)); err != nil {
			b.log.Warn("contestar a Discord", "error", err)
		}
	}
}

func (b *Bot) rememberLang(ctx context.Context, discordID string, l lang) {
	if err := b.links.rememberLang(ctx, discordID, l); err != nil {
		b.log.Warn("guardar el idioma de una persona de Discord", "error", err)
	}
}

func (b *Bot) explain(l lang, command string, err error) string {
	var refusal *Refusal
	switch {
	case errors.As(err, &refusal):
		if refusal.English != "" {
			return escape(l.pick(refusal.Message, refusal.English))
		}
		return escape(refusal.Message)
	case errors.Is(err, ErrCode):
		return l.pick(err.Error(), "that code is not valid or has expired; get a new one in Colmena")
	case errors.Is(err, ErrTries):
		return l.pick(err.Error(), "too many attempts; wait a few minutes")
	}
	b.log.Warn("atender una orden de Discord", "orden", command, "error", err)
	return l.pick("No se pudo hacer. El motivo está en el registro de Colmena.", "That did not work. The reason is in Colmena's log.")
}

var (
	errNotLinked = &Refusal{"Tu Discord no está unido a ninguna cuenta. En Colmena abre «Mi cuenta», pide un código y escribe /vincular.",
		"Your Discord is not linked to any account. In Colmena open “My account”, get a code and type /vincular."}
	errNoServer = &Refusal{"No encuentro ese servidor.", "I can't find that server."}
)

// account es la cuenta unida a quien escribe.
func (b *Bot) account(ctx context.Context, who discordUser) (id, name string, err error) {
	if id, err = b.links.Account(ctx, who.ID); err != nil {
		return "", "", err
	}
	if id == "" {
		return "", "", errNotLinked
	}
	name, err = b.panel.AccountName(ctx, id)
	return id, name, err
}

// visible son los servidores que la cuenta puede ver: los demás no existen para ella.
func (b *Bot) visible(ctx context.Context, account string) ([]Server, error) {
	all, err := b.panel.Servers(ctx)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(slices.Clone(all), func(s Server) bool {
		return b.panel.Permit(ctx, account, s.ID, NeedView) != nil
	}), nil
}

// find busca entre los visibles por identificador (lo que manda la sugerencia) o por nombre.
func find(list []Server, wanted string) (Server, error) {
	var found []Server
	for _, s := range list {
		if s.ID == wanted {
			return s, nil
		}
		if strings.EqualFold(s.Name, wanted) {
			found = append(found, s)
		}
	}
	switch len(found) {
	case 0:
		return Server{}, errNoServer
	case 1:
		return found[0], nil
	}
	return Server{}, &Refusal{"Hay varios servidores con ese nombre: elígelo de la lista que sale al escribir.",
		"Several servers have that name: pick it from the list shown while you type."}
}

func (b *Bot) run(ctx context.Context, who discordUser, i interaction) (string, error) {
	l := i.lang()
	unknown := &Refusal{"No conozco esa orden.", "I don't know that command."}
	switch i.Data.Name {
	case "vincular":
		account, err := b.links.Redeem(ctx, i.option("codigo"), who.ID, who.Username)
		if err != nil {
			return "", err
		}
		b.rememberLang(ctx, who.ID, l)
		name, err := b.panel.AccountName(ctx, account)
		if err == nil {
			err = b.out.linked(ctx, i)
		}
		if err != nil {
			return "", errors.Join(err, b.links.UnlinkDiscord(context.WithoutCancel(ctx), who.ID))
		}
		return fmt.Sprintf(l.pick("Listo: tu Discord quedó unido a la cuenta **%s** de Colmena.",
			"Done: your Discord is now linked to the Colmena account **%s**."), escape(name)), nil
	case "desvincular":
		if err := b.links.UnlinkDiscord(ctx, who.ID); err != nil {
			return "", err
		}
		return l.pick("Tu Discord ya no está unido a ninguna cuenta.", "Your Discord is no longer linked to any account."), nil
	}

	account, _, err := b.account(ctx, who)
	if err != nil {
		return "", err
	}
	switch i.Data.Name {
	case "estado", "jugadores", "encender", "apagar":
	default:
		return "", unknown
	}
	list, err := b.visible(ctx, account)
	if err != nil {
		return "", err
	}
	wanted := i.option("servidor")
	if wanted != "" {
		s, err := find(list, wanted)
		if err != nil {
			return "", err
		}
		list = []Server{s}
	}

	switch i.Data.Name {
	case "estado":
		return b.statusText(ctx, l, account, list), nil
	case "jugadores":
		if wanted != "" {
			if err := b.panel.Permit(ctx, account, list[0].ID, NeedPlayers); err != nil {
				return "", err
			}
		}
		return b.playersText(ctx, l, account, list), nil
	case "encender", "apagar":
		if wanted == "" {
			return "", errNoServer
		}
		s, on := list[0], i.Data.Name == "encender"
		if err := b.panel.Permit(ctx, account, s.ID, NeedPower); err != nil {
			return "", err
		}
		action := ActionStop
		if on {
			action = ActionStart
		}
		if err := b.panel.Power(ctx, account, s.ID, action); err != nil {
			return "", err
		}
		if on {
			return fmt.Sprintf(l.pick("Encendiendo **%s**. Mira cómo va con /estado.", "Starting **%s**. Check on it with /estado."), escape(s.Name)), nil
		}
		return fmt.Sprintf(l.pick("Apagando **%s**.", "Stopping **%s**."), escape(s.Name)), nil
	}
	return "", unknown
}

var states = map[lang]map[string]string{
	spanish: {"stopped": "apagado", "starting": "encendiéndose", "running": "encendido", "stopping": "apagándose", "crashed": "se cerró con un fallo"},
	english: {"stopped": "stopped", "starting": "starting", "running": "running", "stopping": "stopping", "crashed": "crashed"},
}

func (b *Bot) statusText(ctx context.Context, l lang, account string, list []Server) string {
	if len(list) == 0 {
		return l.pick("No tienes ningún servidor.", "You don't have any servers.")
	}
	var out strings.Builder
	for _, s := range list {
		state := states[l][s.State]
		if state == "" {
			state = escape(s.State)
		}
		fmt.Fprintf(&out, "**%s**: %s", escape(s.Name), state)
		if s.State == "running" && b.panel.Permit(ctx, account, s.ID, NeedPlayers) == nil {
			if n := len(s.Players); n == 1 {
				out.WriteString(l.pick(", 1 jugador", ", 1 player"))
			} else {
				fmt.Fprintf(&out, l.pick(", %d jugadores", ", %d players"), n)
			}
		}
		out.WriteByte('\n')
	}
	return out.String()
}

func (b *Bot) playersText(ctx context.Context, l lang, account string, list []Server) string {
	var out strings.Builder
	for _, s := range list {
		if b.panel.Permit(ctx, account, s.ID, NeedPlayers) != nil {
			continue
		}
		names := make([]string, len(s.Players))
		for i, p := range s.Players {
			names[i] = escape(p)
		}
		who := strings.Join(names, ", ")
		switch {
		case s.State != "running":
			who = l.pick("apagado", "offline")
		case who == "":
			who = l.pick("no hay nadie", "nobody is on")
		}
		fmt.Fprintf(&out, "**%s**: %s\n", escape(s.Name), who)
	}
	if out.Len() == 0 {
		return l.pick("No tienes servidores en los que puedas ver los jugadores.", "You have no servers where you can see the players.")
	}
	return out.String()
}

type choice = hublink.Choice

// choices sugiere los servidores sobre los que la cuenta puede usar esa orden.
func (b *Bot) choices(ctx context.Context, who discordUser, i interaction) []choice {
	out := []choice{}
	need, ok := map[string]Need{"estado": NeedView, "jugadores": NeedPlayers, "encender": NeedPower, "apagar": NeedPower}[i.Data.Name]
	if !ok {
		return out
	}
	typed := strings.ToLower(i.option("servidor"))
	if len([]rune(typed)) > maxChoice {
		return out
	}
	account, _, err := b.account(ctx, who)
	if err != nil {
		return out
	}
	list, err := b.visible(ctx, account)
	if err != nil {
		b.log.Warn("sugerir servidores a Discord", "error", err)
		return out
	}
	for _, s := range list {
		if len(out) == maxChoices {
			break
		}
		if s.ID == "" || len([]rune(s.ID)) > maxChoice {
			continue
		}
		if strings.Contains(strings.ToLower(s.Name), typed) && b.panel.Permit(ctx, account, s.ID, need) == nil {
			name := strings.TrimSpace(s.Name)
			if name == "" {
				name = s.ID
			}
			out = append(out, choice{Name: clip(name, maxChoice), Value: s.ID})
		}
	}
	return out
}

// escape evita que un nombre de servidor o de jugador cambie el formato del mensaje.
var markdown = strings.NewReplacer(`\`, `\\`, `*`, `\*`, `_`, `\_`, `~`, `\~`, "`", "\\`", `|`, `\|`, `>`, `\>`,
	`[`, `\[`, `]`, `\]`, `#`, `\#`, "\r", " ", "\n", " ")

func escape(s string) string { return markdown.Replace(s) }

// clip recorta a lo que admite Discord.
func clip(s string, limit int) string {
	if r := []rune(s); len(r) > limit {
		return string(r[:limit-1]) + "…"
	}
	return s
}
