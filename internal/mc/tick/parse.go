package tick

import (
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/skulls562/colmena/internal/mc/versions"
)

// Reading es una medida. Nil es que ese servidor no lo dice.
type Reading struct {
	// TPS son los ciclos por segundo; lo normal es 20.
	TPS *float64
	// MSPT son los milisegundos que tarda cada ciclo de media; por encima de 50 el servidor se retrasa.
	MSPT *float64
}

// probe es un comando y cómo entender lo que contesta.
type probe struct {
	command string
	// read busca en una línea parte de la respuesta y la anota. last indica que ya no hay más.
	read func(line string, into *Reading) (mine, last bool)
}

// normal son los ciclos por segundo de Minecraft si nadie los cambia.
const normal = 20

// querySince es la versión que trajo «tick query» a todos los servidores.
const querySince = "1.20.3"

// probesFor son los comandos que sirven para un servidor; ninguno si no se puede saber. Folia reparte el
// mundo en regiones, cada una con sus ciclos: su respuesta no se resume en un número.
func probesFor(software, mc string) []probe {
	switch software {
	case versions.Paper, versions.Purpur:
		return []probe{{"tps", readTPS}, {"mspt", readMSPT}}
	case versions.Folia:
		return nil
	}
	if versions.IsRelease(mc) && versions.Compare(mc, querySince) >= 0 {
		return []probe{{"tick query", readQuery}}
	}
	return nil
}

const (
	// head es el principio de las líneas del juego, el mismo de la plantilla. Con él pegado, nadie puede
	// imitar una respuesta desde el chat.
	head = `^(?:\[[^\]]*\] ?){1,3}: (?:System chat: )?`
	// number admite coma decimal: Paper 1.21 usa la del idioma del equipo. El asterisco es de Paper, «más de 20».
	number = `\*?(\d{1,6}(?:[.,]\d{1,6})?)`
	triple = number + `/` + number + `/` + number
)

var (
	tpsPattern = regexp.MustCompile(head + `TPS from last [0-9smh, ]+: ` + number + `(?:, |$)`)

	msptHead   = regexp.MustCompile(head + `Server tick times \(avg/min/max\) from last [0-9smh, ]+:`)
	msptValues = regexp.MustCompile(`(?:^|[^\d.,/])` + triple + `, ` + triple + `, ` + triple + `$`)

	// La segunda línea de «tick query» llega sin principio: es la continuación de la anterior.
	queryState   = regexp.MustCompile(head + `The game is (?:running|frozen|sprinting|stepping)`)
	queryTarget  = regexp.MustCompile(head + `Target tick rate: ` + number + ` per second\.?`)
	queryAverage = regexp.MustCompile(`^(?:` + head[1:] + `)?Average time per tick: ` + number + `ms`)
	queryEnd     = regexp.MustCompile(head + `Percentiles: P50: `)
)

func value(text string) *float64 {
	n, err := strconv.ParseFloat(strings.ReplaceAll(text, ",", "."), 64)
	if err != nil {
		return nil
	}
	n = math.Round(n*100) / 100
	return &n
}

func readTPS(line string, into *Reading) (mine, last bool) {
	m := tpsPattern.FindStringSubmatch(line)
	if m == nil {
		return false, false
	}
	into.TPS = value(m[1])
	if into.TPS != nil && *into.TPS > normal && *into.TPS < normal+1 {
		*into.TPS = normal // recién encendido recupera ciclos atrasados y dice 20,2
	}
	return true, true
}

// readMSPT se queda con la media de los últimos 10 segundos: la de 5 baila y la de un minuto tarda en bajar.
func readMSPT(line string, into *Reading) (mine, last bool) {
	if m := msptValues.FindStringSubmatch(line); m != nil {
		into.MSPT = value(m[4])
		return true, true
	}
	return msptHead.MatchString(line), false
}

func readQuery(line string, into *Reading) (mine, last bool) {
	if m := queryTarget.FindStringSubmatch(line); m != nil {
		into.TPS = value(m[1]) // de momento, los que intenta dar
		return true, false
	}
	if m := queryAverage.FindStringSubmatch(line); m != nil {
		into.MSPT = value(m[1])
		if into.TPS != nil && into.MSPT != nil && *into.MSPT > 0 {
			reached := math.Round(min(*into.TPS, 1000/(*into.MSPT))*100) / 100
			into.TPS = &reached
		}
		return true, false
	}
	if queryEnd.MatchString(line) {
		return true, true
	}
	return queryState.MatchString(line), false
}

// unknown es lo que contesta un servidor que no tiene el comando, en una línea o en dos.
var (
	unknown      = regexp.MustCompile(head + `Unknown (?:or incomplete )?command`)
	herePatterns = map[string]*regexp.Regexp{
		"tps":        compileHere("tps"),
		"mspt":       compileHere("mspt"),
		"tick query": compileHere("tick query"),
	}
)

func compileHere(command string) *regexp.Regexp {
	return regexp.MustCompile(head + regexp.QuoteMeta(command) + `<--\[HERE\]$`)
}

func rejected(line, command string) (mine, last bool) {
	if strings.HasSuffix(line, command+"<--[HERE]") {
		re := herePatterns[command]
		if re == nil {
			re = compileHere(command)
		}
		if re.MatchString(line) {
			return true, true
		}
	}
	// Los antiguos lo dicen en una sola línea, y a los nuevos les falta la de arriba.
	return unknown.MatchString(line), strings.Contains(line, "/help")
}
