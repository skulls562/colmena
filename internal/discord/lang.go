package discord

import "strings"

// lang es el idioma en el que se le contesta a alguien: español o inglés.
type lang string

const (
	spanish lang = "es"
	english lang = "en"
)

// langOf traduce el locale que manda Discord. Sin locale queda el español; con otro idioma, el inglés.
func langOf(locale string) lang {
	if locale == "" || strings.HasPrefix(locale, "es") {
		return spanish
	}
	return english
}

func (l lang) pick(es, en string) string {
	if l == english {
		return en
	}
	return es
}
