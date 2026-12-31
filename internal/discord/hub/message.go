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

var discordLinks = []struct {
	pattern string
	cut     int
}{
	{"discord.gg/", len("discord")},
	{"discord.gift/", len("discord")},
	{"discord.new/", len("discord")},
	{"discord.com/invite/", len("discord")},
	{"discordapp.com/invite/", len("discordapp")},
}

// sanitize quita los enlaces y las invitaciones de Discord: el bot es de todos y una Colmena no puede usar su nombre
// para llevar a nadie a otra parte.
func sanitize(s string) string {
	lower := make([]byte, len(s))
	for i := range len(s) {
		b := s[i]
		if b >= 'A' && b <= 'Z' {
			b += 'a' - 'A'
		}
		lower[i] = b
	}
	low := string(lower)
	var out strings.Builder
	for i := 0; i < len(s); {
		cut := 0
		switch {
		case strings.HasPrefix(s[i:], "://"):
			cut = 1
		case strings.HasPrefix(s[i:], "]("):
			cut = 1
		default:
			for _, d := range discordLinks {
				if strings.HasPrefix(low[i:], d.pattern) {
					cut = d.cut
					break
				}
			}
		}
		if cut > 0 {
			if out.Len() == 0 {
				out.Grow(len(s) + 16)
				out.WriteString(s[:i])
			}
			out.WriteString(s[i : i+cut])
			out.WriteString("\u200b")
			i += cut
			continue
		}
		if out.Len() > 0 {
			out.WriteByte(s[i])
		}
		i++
	}
	if out.Len() == 0 {
		return s
	}
	return out.String()
}

// size indica si s tiene entre least y most caracteres.
func size(s string, least, most int) bool {
	n := utf8.RuneCountInString(s)
	return n >= least && n <= most
}

// rebuild vuelve a montar un mensaje de una Colmena copiando solo lo que se admite, y marca sus botones con el vínculo
// de quien lo recibe. Sin tag no admite botones.
func rebuild(m hublink.Message, tag string) (hublink.Message, bool) {
	content := sanitize(m.Content)
	if !size(content, 0, maxContent) || len(m.Embeds) > 1 || len(m.Components) > maxRows ||
		strings.TrimSpace(content) == "" && len(m.Embeds) == 0 || tag == "" && len(m.Components) > 0 {
		return hublink.Message{}, false
	}
	out := hublink.Message{Content: content}
	for _, e := range m.Embeds {
		clean, ok := rebuildEmbed(e)
		if !ok {
			return hublink.Message{}, false
		}
		out.Embeds = append(out.Embeds, clean)
	}
	seenIDs := map[string]bool{}
	for _, row := range m.Components {
		clean, ok := rebuildRow(row, tag, seenIDs)
		if !ok {
			return hublink.Message{}, false
		}
		out.Components = append(out.Components, clean)
	}
	return out, true
}

func rebuildEmbed(e hublink.Embed) (hublink.Embed, bool) {
	title, desc := sanitize(e.Title), sanitize(e.Description)
	total := utf8.RuneCountInString(title) + utf8.RuneCountInString(desc)
	if !size(title, 0, maxTitle) || !size(desc, 0, maxDescription) || len(e.Fields) > maxFields || e.Color < 0 || e.Color > maxColor {
		return hublink.Embed{}, false
	}
	out := hublink.Embed{Title: title, Description: desc, Color: e.Color}
	for _, f := range e.Fields {
		name, val := sanitize(f.Name), sanitize(f.Value)
		total += utf8.RuneCountInString(name) + utf8.RuneCountInString(val)
		if !size(name, 1, maxFieldName) || !size(val, 1, maxFieldValue) {
			return hublink.Embed{}, false
		}
		out.Fields = append(out.Fields, hublink.Field{Name: name, Value: val})
	}
	return out, total > 0 && total <= maxEmbedText
}

// rebuildRow admite una fila con botones o con un solo menú.
func rebuildRow(row hublink.Component, tag string, seenIDs map[string]bool) (hublink.Component, bool) {
	n := len(row.Components)
	if row.Type != componentRow || n == 0 || n > maxButtons {
		return hublink.Component{}, false
	}
	out := hublink.Component{Type: componentRow}
	for _, c := range row.Components {
		id, ok := tagged(tag, c.CustomID)
		if !ok || seenIDs[id] {
			return hublink.Component{}, false
		}
		seenIDs[id] = true
		clean := hublink.Component{Type: c.Type, CustomID: id, Disabled: c.Disabled}
		switch {
		case c.Type == componentButton && c.Style >= 1 && c.Style <= lastPlainStyle:
			label := sanitize(c.Label)
			if !size(label, 1, maxLabel) {
				return hublink.Component{}, false
			}
			clean.Style, clean.Label = c.Style, label
		case c.Type == componentSelect && n == 1 && len(c.Options) > 0 && len(c.Options) <= maxOptions:
			placeholder := sanitize(c.Placeholder)
			if !size(placeholder, 0, maxPlaceholder) {
				return hublink.Component{}, false
			}
			clean.Placeholder = placeholder
			seenVals, defaults := map[string]bool{}, 0
			for _, o := range c.Options {
				label := sanitize(o.Label)
				if !size(label, 1, maxOption) || !size(o.Value, 1, maxOption) || seenVals[o.Value] {
					return hublink.Component{}, false
				}
				seenVals[o.Value] = true
				if o.Default {
					if defaults++; defaults > 1 {
						return hublink.Component{}, false
					}
				}
				clean.Options = append(clean.Options, hublink.Option{Label: label, Value: o.Value, Default: o.Default})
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
		name := sanitize(c.Name)
		if !size(name, 1, maxOption) || !size(c.Value, 1, maxOption) {
			return nil, false
		}
		out[i] = hublink.Choice{Name: name, Value: c.Value}
	}
	return out, true
}
