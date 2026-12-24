package console

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/skulls562/colmena/internal/template"
)

const (
	maxLineBytes  = 4096
	maxPlayerName = 64
)

// Secuencias de color y control de terminal (CSI, OSC y las de un carácter).
var ansiPattern = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)?|\x1b[@-_]?`)

// ReadLines lee líneas hasta el final y llama a fn con cada una, ya limpia. Parte las
// líneas larguísimas para que un juego no pueda agotar la memoria de Colmena. whole es
// false si al texto le falta su principio: no se debe interpretar, porque un jugador
// podría fabricar así una línea que parezca del servidor.
func ReadLines(r io.Reader, fn func(text string, whole bool)) error {
	br := bufio.NewReaderSize(r, maxLineBytes)
	continues := false
	for {
		chunk, err := br.ReadSlice('\n')
		overwritten := bytes.IndexByte(bytes.TrimRight(chunk, "\r\n"), '\r') >= 0
		if text := Clean(string(chunk)); text != "" {
			fn(text, !continues && !overwritten)
		}
		continues = errors.Is(err, bufio.ErrBufferFull)
		switch {
		case err == nil || errors.Is(err, bufio.ErrBufferFull):
		case errors.Is(err, io.EOF):
			return nil
		default:
			return err
		}
	}
}

// Clean quita colores y caracteres de control, y repara textos que no son UTF-8.
func Clean(s string) string {
	s = strings.TrimRight(s, "\r\n")
	// Una barra de progreso reescribe la misma línea: solo cuenta lo último.
	if i := strings.LastIndexByte(s, '\r'); i >= 0 {
		s = s[i+1:]
	}
	if !utf8.ValidString(s) {
		s = fromLatin1(s)
	}
	s = ansiPattern.ReplaceAllString(s, "")
	s = strings.Map(func(r rune) rune {
		if r != '\t' && (unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r)) {
			return -1
		}
		return r
	}, s)
	return strings.TrimRight(s, " \t")
}

// fromLatin1 lee cada byte como un carácter: es lo que imprimen muchos programas
// antiguos de Windows con tildes.
func fromLatin1(s string) string {
	runes := make([]rune, len(s))
	for i := range len(s) {
		runes[i] = rune(s[i])
	}
	return string(runes)
}

// Facts es lo que se deduce de una línea.
type Facts struct {
	Level      string
	Ready      bool
	Join       string
	Leave      string
	Players    *int
	PlayersMax *int
}

// Parser aplica los patrones de una plantilla. No es apto para uso simultáneo.
type Parser struct {
	patterns  template.Patterns
	lastLevel string
}

// NewParser crea un intérprete para una plantilla.
func NewParser(p template.Patterns) *Parser {
	return &Parser{patterns: p, lastLevel: LevelInfo}
}

// Parse interpreta una línea ya limpia. De una incompleta (ver ReadLines) no deduce nada.
func (p *Parser) Parse(line string, whole bool) Facts {
	if !whole {
		return Facts{Level: p.lastLevel}
	}
	f := Facts{Level: p.level(line)}
	if p.patterns.Chat != nil && p.patterns.Chat.MatchString(line) {
		// Lo que escribe un jugador no puede fingir un «listo» ni una entrada.
		f.Level, p.lastLevel = LevelChat, LevelChat
		return f
	}
	f.Ready = p.patterns.Ready != nil && p.patterns.Ready.MatchString(line)
	f.Join = player(p.patterns.Join, line)
	f.Leave = player(p.patterns.Leave, line)
	for _, re := range p.patterns.Metrics {
		m := re.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		f.Players = number(re, m, "players", f.Players)
		f.PlayersMax = number(re, m, "players_max", f.PlayersMax)
	}
	return f
}

func (p *Parser) level(line string) string {
	re := p.patterns.Level
	if re == nil {
		return LevelInfo
	}
	m := re.FindStringSubmatch(line)
	if m == nil {
		// Las líneas con sangría suelen continuar la anterior (trazas de error).
		if strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") {
			return p.lastLevel
		}
		p.lastLevel = LevelInfo
		return LevelInfo
	}
	level, ok := p.patterns.Levels[strings.ToLower(m[re.SubexpIndex("level")])]
	if !ok {
		level = LevelInfo
	}
	p.lastLevel = level
	return level
}

func player(re *regexp.Regexp, line string) string {
	if re == nil {
		return ""
	}
	m := re.FindStringSubmatch(line)
	if m == nil {
		return ""
	}
	name := strings.TrimSpace(m[re.SubexpIndex("player")])
	if utf8.RuneCountInString(name) > maxPlayerName {
		return ""
	}
	return name
}

func number(re *regexp.Regexp, m []string, group string, previous *int) *int {
	i := re.SubexpIndex(group)
	if i < 0 {
		return previous
	}
	n, err := strconv.Atoi(m[i])
	if err != nil || n < 0 {
		return previous
	}
	return &n
}
