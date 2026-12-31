package hub

import (
	"strings"
	"unicode/utf8"

	"github.com/skulls562/colmena/internal/discord/hublink"
)

// Límites de Discord: https://docs.discord.com/developers/resources/message y …/components/reference
const (
	maxContent     = 2000
	maxTitle       = 256
	maxDescription = 4096
	maxFields      = 25
	maxFieldName   = 256
	maxFieldValue  = 1024
	maxEmbedText   = 6000
	maxColor       = 0xFFFFFF
	maxRows        = 5
	maxButtons     = 5
	maxLabel       = 80
	maxOptions     = 25
	maxOption      = 100
	maxPlaceholder = 150
	maxCustomID    = 100

	componentRow    = 1
	componentButton = 2
	componentSelect = 3
	lastPlainStyle  = 4 // el 5 es un enlace

	tagSize = 16
)

// plain quita los enlaces: el bot es de todos y una Colmena no puede usar su nombre para llevar a nadie a otra parte.
var plain = strings.NewReplacer("://", ":\u200b//", "](", "]\u200b(")

// size indica si s tiene entre least y most caracteres.
func size(s string, least, most int) bool {
	n := utf8.RuneCountInString(s)
	return n >= least && n <= most
}

// rebuild vuelve a montar un mensaje de una Colmena copiando solo lo que se admite, y marca sus botones con el vínculo
// de quien lo recibe. Sin tag no admite botones.
func rebuild(m hublink.Message, tag string) (hublink.Message, bool) {
	if !size(m.Content, 0, maxContent) || len(m.Embeds) > 1 || len(m.Components) > maxRows || m.Content == "" && len(m.Embeds) == 0 ||
		tag == "" && len(m.Components) > 0 {
		return hublink.Message{}, false
	}
	out := hublink.Message{Content: plain.Replace(m.Content)}
	for _, e := range m.Embeds {
		clean, ok := rebuildEmbed(e)
		if !ok {
			return hublink.Message{}, false
		}
		out.Embeds = append(out.Embeds, clean)
	}
	for _, row := range m.Components {
		clean, ok := rebuildRow(row, tag)
		if !ok {
			return hublink.Message{}, false
		}
		out.Components = append(out.Components, clean)
	}
	return out, true
}

func rebuildEmbed(e hublink.Embed) (hublink.Embed, bool) {
	total := utf8.RuneCountInString(e.Title) + utf8.RuneCountInString(e.Description)
	if !size(e.Title, 0, maxTitle) || !size(e.Description, 0, maxDescription) || len(e.Fields) > maxFields || e.Color < 0 || e.Color > maxColor {
		return hublink.Embed{}, false
	}
	out := hublink.Embed{Title: plain.Replace(e.Title), Description: plain.Replace(e.Description), Color: e.Color}
	for _, f := range e.Fields {
		total += utf8.RuneCountInString(f.Name) + utf8.RuneCountInString(f.Value)
		if !size(f.Name, 1, maxFieldName) || !size(f.Value, 1, maxFieldValue) {
			return hublink.Embed{}, false
		}
		out.Fields = append(out.Fields, hublink.Field{Name: plain.Replace(f.Name), Value: plain.Replace(f.Value)})
	}
	return out, total > 0 && total <= maxEmbedText
}

// rebuildRow admite una fila con botones o con un solo menú.
func rebuildRow(row hublink.Component, tag string) (hublink.Component, bool) {
	n := len(row.Components)
	if row.Type != componentRow || n == 0 || n > maxButtons {
		return hublink.Component{}, false
	}
	out := hublink.Component{Type: componentRow}
	for _, c := range row.Components {
		id, ok := tagged(tag, c.CustomID)
		if !ok {
			return hublink.Component{}, false
		}
		clean := hublink.Component{Type: c.Type, CustomID: id, Disabled: c.Disabled}
		switch {
		case c.Type == componentButton && c.Style >= 1 && c.Style <= lastPlainStyle && size(c.Label, 1, maxLabel):
			clean.Style, clean.Label = c.Style, plain.Replace(c.Label)
		case c.Type == componentSelect && n == 1 && len(c.Options) > 0 && len(c.Options) <= maxOptions && size(c.Placeholder, 0, maxPlaceholder):
			clean.Placeholder = plain.Replace(c.Placeholder)
			for _, o := range c.Options {
				if !size(o.Label, 1, maxOption) || !size(o.Value, 1, maxOption) {
					return hublink.Component{}, false
				}
				clean.Options = append(clean.Options, hublink.Option{Label: plain.Replace(o.Label), Value: o.Value, Default: o.Default})
			}
		default:
			return hublink.Component{}, false
		}
		out.Components = append(out.Components, clean)
	}
	return out, true
}

// tagged pone la marca del vínculo delante del identificador de un botón.
func tagged(tag, id string) (string, bool) {
	out := tag + ":" + id
	return out, id != "" && len(out) <= maxCustomID && !strings.ContainsFunc(id, func(r rune) bool { return r <= ' ' || r > '~' })
}

// rebuildChoices comprueba las sugerencias.
func rebuildChoices(list []hublink.Choice) ([]hublink.Choice, bool) {
	if len(list) > maxOptions {
		return nil, false
	}
	out := make([]hublink.Choice, len(list))
	for i, c := range list {
		if !size(c.Name, 1, maxOption) || !size(c.Value, 1, maxOption) {
			return nil, false
		}
		out[i] = hublink.Choice{Name: plain.Replace(c.Name), Value: c.Value}
	}
	return out, true
}
