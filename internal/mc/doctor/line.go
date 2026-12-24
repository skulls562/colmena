package doctor

import (
	"regexp"
	"strings"

	"github.com/skulls562/colmena/internal/console"
	"github.com/skulls562/colmena/internal/mc/players"
)

// headerPattern es la cabecera que el propio servidor pone a cada línea de su registro: una marca
// de hora, a veces el hilo y el nivel, y a veces el nombre del registrador. Con los tres formatos
// reales:
//
//	Paper:            [12:34:56 INFO]: mensaje
//	Vanilla y Fabric: [12:34:56] [Server thread/INFO]: mensaje
//	Forge y NeoForge: [24dic.2026 12:34:56.789] [Server thread/INFO] [net.minecraft.x/]: mensaje
//
// La primera marca empieza por una cifra: «[Server]» o «[Amigo]» no valen. Lo que escribe un jugador
// va siempre después de esta cabecera, nunca dentro.
var headerPattern = regexp.MustCompile(`^\[\d[^\]\n]{0,60}\] ?(?:\[[^\]\n]{0,60}\] ?){0,2}(?:\([\w.$-]{1,48}\) ?)?:? ?`)

// Line es una línea de la consola lista para las reglas.
type Line struct {
	// Text es la línea entera, ya sin colores ni caracteres de control.
	Text string
	// Body es lo que dice la línea sin su cabecera; si no tiene cabecera, es Text.
	Body string
	// Framed indica que la línea trae la cabecera del servidor. Las que no (la salida de Java antes de
	// que arranque el juego, las trazas de una excepción) no las puede escribir un jugador.
	Framed bool
	// Level es el nivel que le dio la plantilla: debug, info, warn o error.
	Level string
}

// classify prepara una línea. Las de chat, las órdenes de quien maneja Colmena y los avisos de
// Colmena no son salida del juego y no se analizan nunca: devuelve false.
func classify(level, text string) (Line, bool) {
	switch level {
	case console.LevelChat, console.LevelCommand, console.LevelSystem:
		return Line{}, false
	}
	l := Line{Text: text, Body: text, Level: level}
	if loc := headerPattern.FindStringIndex(text); loc != nil {
		l.Framed, l.Body = true, text[loc[1]:]
	}
	return l, true
}

var (
	// Sin límites de palabra: es mejor tapar de más (también dentro de un número largo) que dejar una dirección.
	ipv4 = regexp.MustCompile(`(?:\d{1,3}\.){3}\d{1,3}(?::\d{1,5})?`)
	// Una dirección IPv6 completa (ocho grupos) o abreviada con «::»; una hora como 10:00:05 no lo es.
	ipv6 = regexp.MustCompile(`\b(?:[0-9a-fA-F]{1,4}:){7}[0-9a-fA-F]{1,4}\b|(?:\b[0-9a-fA-F]{1,4})?(?::[0-9a-fA-F]{1,4}){0,6}::(?:[0-9a-fA-F]{1,4}:){0,6}[0-9a-fA-F]{0,4}\b`)
)

const maxExample = 300

// evidence deja una línea lista para enseñarse o para dársela a un asistente: sin direcciones IP y
// con tope de longitud. Sigue siendo un dato no confiable.
func evidence(text string) string { return players.Sanitize(HideAddresses(text), maxExample) }

// HideAddresses tapa las direcciones IP de un texto.
func HideAddresses(text string) string {
	return ipv6.ReplaceAllString(ipv4.ReplaceAllString(text, "[ip]"), "[ip]")
}

// normalize reduce una línea a su «forma» para agrupar las que solo cambian en los números.
func normalize(body string) string {
	var b strings.Builder
	digit := false
	for _, r := range strings.ToLower(body) {
		if r >= '0' && r <= '9' {
			if !digit {
				b.WriteByte('#')
			}
			digit = true
			continue
		}
		digit = false
		b.WriteRune(r)
	}
	out := []rune(b.String())
	return string(out[:min(len(out), 120)])
}
