package discord

import (
	"context"
	"net/url"
)

// Componentes y embeds: https://docs.discord.com/developers/components/reference
// Límites usados: 5 filas, 5 botones por fila, 25 opciones por menú, 100 caracteres de custom_id, 6000 entre los embeds.

const (
	answerDeferredUpdate = 6 // admite una pulsación; después se edita el mensaje en el que se pulsó

	componentRow    = 1
	componentButton = 2
	componentSelect = 3

	styleSecondary = 2
	styleSuccess   = 3
	styleDanger    = 4

	honey = 0xFFC21E

	maxCustomID  = 100
	maxOptions   = 25
	maxFields    = 10
	maxEmbedText = 5500
)

type component struct {
	Type        int            `json:"type"`
	Style       int            `json:"style,omitempty"`
	Label       string         `json:"label,omitempty"`
	CustomID    string         `json:"custom_id,omitempty"`
	Disabled    bool           `json:"disabled,omitempty"`
	Placeholder string         `json:"placeholder,omitempty"`
	Options     []selectOption `json:"options,omitempty"`
	Components  []component    `json:"components,omitempty"`
}

type selectOption struct {
	Label   string `json:"label"`
	Value   string `json:"value"`
	Default bool   `json:"default,omitempty"`
}

type field struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type embed struct {
	Title       string  `json:"title,omitempty"`
	Description string  `json:"description,omitempty"`
	Color       int     `json:"color"`
	Fields      []field `json:"fields,omitempty"`
}

type mentions struct {
	Parse []string `json:"parse"`
}

var noMentions = mentions{Parse: []string{}}

// reply es un mensaje del bot. Los tres primeros campos van siempre: así una edición quita lo que hubiera.
type reply struct {
	Content         string      `json:"content"`
	Embeds          []embed     `json:"embeds"`
	Components      []component `json:"components"`
	AllowedMentions mentions    `json:"allowed_mentions"`
	Flags           int         `json:"flags,omitempty"`
}

func textReply(text string) reply {
	return reply{Content: clip(text, maxContent), Embeds: []embed{}, Components: []component{}, AllowedMentions: noMentions}
}

func embedReply(e embed, rows ...component) reply {
	e.Color = honey
	return reply{Embeds: []embed{e}, Components: append([]component{}, rows...), AllowedMentions: noMentions}
}

func row(items ...component) component { return component{Type: componentRow, Components: items} }

func btn(style int, label, id string, disabled bool) component {
	return component{Type: componentButton, Style: style, Label: label, CustomID: id, Disabled: disabled}
}

func original(i interaction) string {
	return "/webhooks/" + i.ApplicationID + "/" + url.PathEscape(i.Token) + "/messages/@original"
}

// edit cambia la respuesta a una orden o el mensaje en el que se pulsó.
func (b *Bot) edit(ctx context.Context, i interaction, m reply) {
	m.AllowedMentions = noMentions
	if err := b.request(ctx, "PATCH", original(i), "actualizar el mensaje", false, m, nil); err != nil {
		b.log.Warn("contestar a Discord", "error", err)
	}
}

// followUp manda otro mensaje tras una pulsación; con private solo lo ve quien pulsó. Devuelve su id.
func (b *Bot) followUp(ctx context.Context, i interaction, m reply, private bool) (string, error) {
	m.AllowedMentions = noMentions
	if private {
		m.Flags = ephemeral
	}
	var out struct {
		ID string `json:"id"`
	}
	path := "/webhooks/" + i.ApplicationID + "/" + url.PathEscape(i.Token)
	err := b.request(ctx, "POST", path, "mandar un mensaje", false, m, &out)
	return out.ID, err
}

func (b *Bot) tell(ctx context.Context, i interaction, text string) {
	if _, err := b.followUp(ctx, i, textReply(text), true); err != nil {
		b.log.Warn("contestar a Discord", "error", err)
	}
}
