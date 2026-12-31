package content

import "strings"

// El lector de aquí entiende solo la parte de TOML que usan las fichas de Forge y NeoForge. Un
// decodificador completo guarda la ruta entera de cada clave, y con tablas muy anidadas una ficha
// de pocos KB gasta gigas de memoria. Este recorre el texto una vez y guarda unas pocas claves.

// maxTables acota las tablas de una ficha; las de verdad tienen unas decenas.
const maxTables = 1000

// tomlTable es una tabla con las claves que interesan: textos, booleanos y listas de textos.
type tomlTable struct {
	name   string // sin corchetes ni comillas; vacío en las claves sueltas del principio
	values map[string]any
}

var tomlKeys = map[string]bool{
	"modId": true, "version": true, "displayName": true, "logoFile": true, "provides": true, "clientSideOnly": true, "mandatory": true, "type": true, "side": true,
}

type tomlReader struct {
	s string
	i int
}

// parseTOML lee las tablas en orden. Lo que no entiende se lo salta.
func parseTOML(data []byte) []tomlTable {
	r := &tomlReader{s: string(data)}
	list := []tomlTable{{values: map[string]any{}}}
	for r.space(); r.i < len(r.s); r.space() {
		if r.s[r.i] == '[' {
			if len(list) >= maxTables {
				return list
			}
			line := r.line()
			name, _, _ := strings.Cut(strings.TrimLeft(line, "[ \t"), "]")
			list = append(list, tomlTable{strings.NewReplacer(`"`, "", "'", "", " ", "").Replace(name), map[string]any{}})
			continue
		}
		key, _, found := strings.Cut(r.peekLine(), "=")
		if !found {
			r.line()
			continue
		}
		r.i += len(key) + 1
		value := r.value()
		if key = strings.Trim(key, " \t\"'"); tomlKeys[key] && value != nil {
			list[len(list)-1].values[key] = value
		}
		r.line() // lo que quede, como un comentario
	}
	return list
}

// space salta espacios, líneas vacías y comentarios.
func (r *tomlReader) space() {
	for r.i < len(r.s) {
		switch r.s[r.i] {
		case ' ', '\t', '\r', '\n':
			r.i++
		case '#':
			r.line()
		default:
			return
		}
	}
}

func (r *tomlReader) peekLine() string {
	line, _, _ := strings.Cut(r.s[r.i:], "\n")
	return line
}

func (r *tomlReader) line() string {
	line := r.peekLine()
	r.i = min(r.i+len(line)+1, len(r.s))
	return line
}

// value lee un valor. Devuelve nil si no es de los que se usan.
func (r *tomlReader) value() any {
	for r.i < len(r.s) && (r.s[r.i] == ' ' || r.s[r.i] == '\t') {
		r.i++
	}
	if r.i >= len(r.s) {
		return nil
	}
	switch r.s[r.i] {
	case '"', '\'':
		return r.text()
	case '[':
		return r.list()
	case '{':
		r.skip()
		return nil
	}
	start := r.i
	for r.i < len(r.s) && !strings.ContainsRune(" \t\r\n,]}#", rune(r.s[r.i])) {
		r.i++
	}
	switch r.s[start:r.i] {
	case "true":
		return true
	case "false":
		return false
	}
	return nil
}

// text lee un texto entre comillas de cualquiera de los cuatro tipos.
func (r *tomlReader) text() string {
	quote := r.s[r.i : r.i+1]
	if long := strings.Repeat(quote, 3); strings.HasPrefix(r.s[r.i:], long) {
		body, _, _ := strings.Cut(r.s[r.i+3:], long)
		r.i = min(r.i+len(body)+6, len(r.s))
		return body
	}
	start := r.i + 1
	for r.i = start; r.i < len(r.s) && r.s[r.i] != quote[0] && r.s[r.i] != '\n'; r.i++ {
		if quote == `"` && r.s[r.i] == '\\' {
			r.i++
		}
	}
	end := min(r.i, len(r.s))
	r.i = min(r.i+1, len(r.s))
	return strings.ReplaceAll(r.s[start:end], `\"`, `"`)
}

// list lee una lista de textos.
func (r *tomlReader) list() []any {
	out := []any{}
	r.i++
	for r.space(); r.i < len(r.s); r.space() {
		switch r.s[r.i] {
		case ']':
			r.i++
			return out
		case '"', '\'':
			if x := r.text(); len(out) < maxList {
				out = append(out, x)
			}
		case '[', '{':
			r.skip()
		default:
			r.i++
		}
	}
	return out
}

// skip salta una lista o tabla con todo lo que lleve dentro, sin recursión.
func (r *tomlReader) skip() {
	for depth := 0; r.i < len(r.s); {
		switch r.s[r.i] {
		case '"', '\'':
			r.text()
			continue
		case '#':
			r.line()
			continue
		case '[', '{':
			depth++
		case ']', '}':
			depth--
		}
		if r.i++; depth <= 0 {
			return
		}
	}
}
