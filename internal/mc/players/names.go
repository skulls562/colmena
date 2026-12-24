// Package players sabe de la gente de un servidor de Minecraft: quién está conectado, los
// archivos de operadores, vetos y lista blanca, y el catálogo cerrado de acciones que Colmena
// ofrece sobre ella. Nada de lo que llega de fuera (la API, la consola, los archivos de la
// instancia) se pega a un comando sin pasar antes por la validación de este paquete.
package players

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// namePattern es un nombre de Minecraft: de 1 a 16 letras, cifras o guiones bajos. Los jugadores
// de Bedrock que entran por Floodgate llevan un punto delante.
var namePattern = regexp.MustCompile(`^\.?[A-Za-z0-9_]{1,16}$`)

// ValidName indica si s es un nombre de jugador que se puede poner en un comando.
func ValidName(s string) bool { return namePattern.MatchString(s) }

// maxLine es lo más largo que puede ser un texto de una sola línea (un anuncio, un motivo).
const maxLine = 200

// OneLine valida un texto libre de una sola línea: sin saltos ni caracteres de control o de
// formato (también los que cambian el sentido de lectura), con tope de longitud. Devuelve el
// texto sin espacios en los extremos; vacío si no vale.
func OneLine(s string) (string, bool) {
	if !utf8.ValidString(s) {
		return "", false
	}
	for _, r := range s {
		if !unicode.IsPrint(r) {
			return "", false
		}
	}
	s = strings.TrimSpace(s)
	if s == "" || utf8.RuneCountInString(s) > maxLine {
		return "", false
	}
	return s, true
}

// Sanitize deja un texto leído de un archivo o de la consola listo para mostrarse: una línea,
// sin caracteres de control y con un tope de longitud. Nunca falla: lo raro se cambia por un
// espacio.
func Sanitize(s string, limit int) string {
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "?")
	}
	s = strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return ' '
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if runes := []rune(s); len(runes) > limit {
		s = string(runes[:limit])
	}
	return s
}
