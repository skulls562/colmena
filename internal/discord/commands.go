package discord

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"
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
}

type definition struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Options     []option `json:"options,omitempty"`
	// Contexts: servidores de Discord (0) y mensajes directos con el bot (1).
	Contexts     []int `json:"contexts"`
	Integrations []int `json:"integration_types"`
}

func definitions() []definition {
	server := func(required bool) []option {
		return []option{{Type: optionString, Name: "servidor", Description: "Nombre del servidor", Required: required, Autocomplete: true}}
	}
	list := []definition{
		{Name: "panel", Description: "Tu panel de control: estado y botones"},
		{Name: "estado", Description: "Cómo están tus servidores", Options: server(false)},
		{Name: "jugadores", Description: "Quién está conectado", Options: server(false)},
		{Name: "encender", Description: "Enciende un servidor", Options: server(true)},
		{Name: "apagar", Description: "Apaga un servidor", Options: server(true)},
		{Name: "vincular", Description: "Une tu Discord a tu cuenta de Colmena", Options: []option{
			{Type: optionString, Name: "codigo", Description: "El código que te da Colmena en «Mi cuenta»", Required: true}}},
		{Name: "desvincular", Description: "Separa tu Discord de tu cuenta de Colmena"},
	}
	for i := range list {
		list[i].Contexts, list[i].Integrations = []int{0, 1}, []int{0}
	}
	return list
}

// register deja en Discord exactamente estas órdenes.
func (b *Bot) register(ctx context.Context, applicationID string) {
	err := b.request(ctx, "PUT", "/applications/"+applicationID+"/commands", "registrar las órdenes", true, definitions(), nil)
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

type interaction struct {
	ID            string `json:"id"`
	ApplicationID string `json:"application_id"`
	Type          int    `json:"type"`
	Token         string `json:"token"`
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
		CustomID string   `json:"custom_id"`
		Values   []string `json:"values"`
		Name     string   `json:"name"`
		Options  []struct {
			Name    string `json:"name"`
			Value   any    `json:"value"`
			Focused bool   `json:"focused"`
		} `json:"options"`
	} `json:"data"`
}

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
	callback := "/interactions/" + i.ID + "/" + url.PathEscape(i.Token) + "/callback"
	switch i.Type {
	case kindComponent:
		b.component(ctx, who, i)
	case kindAutocomplete:
		body := map[string]any{"type": answerChoices, "data": map[string]any{"choices": b.choices(ctx, who, i)}}
		if err := b.request(ctx, "POST", callback, "sugerir servidores", false, body, nil); err != nil {
			b.log.Warn("contestar a Discord", "error", err)
		}
	case kindCommand:
		body := map[string]any{"type": answerDeferred, "data": map[string]any{"flags": ephemeral}}
		if err := b.request(ctx, "POST", callback, "admitir la orden", false, body, nil); err != nil {
			b.log.Warn("contestar a Discord", "error", err)
			return
		}
		if i.Data.Name == "panel" {
			b.edit(ctx, i, b.openPanel(ctx, who, i))
			return
		}
		text, err := b.run(ctx, who, i)
		if err != nil {
			text = b.explain(i.Data.Name, err)
		}
		edit := map[string]any{"content": clip(text, maxContent), "allowed_mentions": noMentions}
		if err := b.request(ctx, "PATCH", original(i), "contestar la orden", false, edit, nil); err != nil {
			b.log.Warn("contestar a Discord", "error", err)
		}
	}
}

func (b *Bot) explain(command string, err error) string {
	var refusal *Refusal
	switch {
	case errors.As(err, &refusal):
		return escape(refusal.Message)
	case errors.Is(err, ErrCode), errors.Is(err, ErrTries):
		return err.Error()
	}
	b.log.Warn("atender una orden de Discord", "orden", command, "error", err)
	return "No se pudo hacer. El motivo está en el registro de Colmena."
}

var (
	errNotLinked = &Refusal{"Tu Discord no está unido a ninguna cuenta. En Colmena abre «Mi cuenta», pide un código y escribe /vincular."}
	errNoServer  = &Refusal{"No encuentro ese servidor."}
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
	return Server{}, &Refusal{"Hay varios servidores con ese nombre: elígelo de la lista que sale al escribir."}
}

func (b *Bot) run(ctx context.Context, who discordUser, i interaction) (string, error) {
	switch i.Data.Name {
	case "vincular":
		account, err := b.links.Redeem(ctx, i.option("codigo"), who.ID, who.Username)
		if err != nil {
			return "", err
		}
		name, err := b.panel.AccountName(ctx, account)
		if err != nil {
			return "", err
		}
		return "Listo: tu Discord quedó unido a la cuenta **" + escape(name) + "** de Colmena.", nil
	case "desvincular":
		if err := b.links.UnlinkDiscord(ctx, who.ID); err != nil {
			return "", err
		}
		return "Tu Discord ya no está unido a ninguna cuenta.", nil
	}

	account, _, err := b.account(ctx, who)
	if err != nil {
		return "", err
	}
	switch i.Data.Name {
	case "estado", "jugadores", "encender", "apagar":
	default:
		return "", &Refusal{"No conozco esa orden."}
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
		return b.statusText(ctx, account, list), nil
	case "jugadores":
		if wanted != "" {
			if err := b.panel.Permit(ctx, account, list[0].ID, NeedPlayers); err != nil {
				return "", err
			}
		}
		return b.playersText(ctx, account, list), nil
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
			return "Encendiendo **" + escape(s.Name) + "**. Mira cómo va con /estado.", nil
		}
		return "Apagando **" + escape(s.Name) + "**.", nil
	}
	return "", &Refusal{"No conozco esa orden."}
}

var states = map[string]string{
	"stopped": "apagado", "starting": "encendiéndose", "running": "encendido", "stopping": "apagándose", "crashed": "se cerró con un fallo",
}

func (b *Bot) statusText(ctx context.Context, account string, list []Server) string {
	if len(list) == 0 {
		return "No tienes ningún servidor."
	}
	var out strings.Builder
	for _, s := range list {
		state := states[s.State]
		if state == "" {
			state = escape(s.State)
		}
		fmt.Fprintf(&out, "**%s**: %s", escape(s.Name), state)
		if s.State == "running" && b.panel.Permit(ctx, account, s.ID, NeedPlayers) == nil {
			if n := len(s.Players); n == 1 {
				out.WriteString(", 1 jugador")
			} else {
				fmt.Fprintf(&out, ", %d jugadores", n)
			}
		}
		out.WriteByte('\n')
	}
	return out.String()
}

func (b *Bot) playersText(ctx context.Context, account string, list []Server) string {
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
			who = "apagado"
		case who == "":
			who = "no hay nadie"
		}
		fmt.Fprintf(&out, "**%s**: %s\n", escape(s.Name), who)
	}
	if out.Len() == 0 {
		return "No tienes servidores en los que puedas ver los jugadores."
	}
	return out.String()
}

type choice struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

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
			out = append(out, choice{clip(name, maxChoice), s.ID})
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
