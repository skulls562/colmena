// Package props lee y cambia server.properties, el archivo de ajustes de Minecraft, sin perder
// sus comentarios ni su orden, y describe cada ajuste para poder enseñarlo y validarlo.
package props

import (
	"bytes"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// File es un server.properties. No se modifica: With devuelve otro.
type File struct {
	lines  []line
	values map[string]string // el último valor de cada clave
}

// line es una línea lógica. En los comentarios y las líneas vacías key es "" y solo hay raw.
type line struct{ raw, key, value string }

// Parse lee el formato .properties de Java. Nunca falla: lo que no entiende lo conserva.
func Parse(data []byte) File {
	text := string(bytes.TrimPrefix(data, []byte("\ufeff")))
	if !utf8.ValidString(text) { // Minecraft guardaba en Latin-1 hasta hace poco
		runes := make([]rune, len(text))
		for i := range len(text) {
			runes[i] = rune(text[i])
		}
		text = string(runes)
	}
	text = strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(text)
	text = strings.TrimSuffix(text, "\n")
	if text == "" {
		return File{}
	}
	var f File
	natural := strings.Split(text, "\n")
	if last := &natural[len(natural)-1]; continues(*last) {
		// Java ignora una barra final sin línea detrás. Conservarla haría que la primera clave que
		// se añada después pasara a ser parte de este valor.
		*last = strings.TrimSuffix(*last, `\`)
	}
	for i := 0; i < len(natural); i++ {
		raw := natural[i]
		logical := strings.TrimLeft(raw, " \t\f")
		if logical == "" || logical[0] == '#' || logical[0] == '!' {
			f.lines = append(f.lines, line{raw: raw})
			continue
		}
		if continues(logical) && i+1 < len(natural) {
			first := i
			var joined strings.Builder
			for part := logical; ; part = strings.TrimLeft(natural[i], " \t\f") {
				if !continues(part) || i+1 == len(natural) {
					joined.WriteString(part)
					break
				}
				joined.WriteString(part[:len(part)-1])
				i++
			}
			raw, logical = strings.Join(natural[first:i+1], "\n"), joined.String()
		}
		key, value := split(logical)
		if malformed(logical) { // Java no lee el archivo entero: se escribe tal como se entiende aquí
			raw = escape(unescape(key), true) + "=" + escape(unescape(value), false)
		}
		f.lines = append(f.lines, line{raw, unescape(key), unescape(value)})
	}
	return f.indexed()
}

// indexed rellena values. Si una clave está repetida vale la última, como en Java.
func (f File) indexed() File {
	f.values = make(map[string]string, len(f.lines))
	for _, l := range f.lines {
		if l.key != "" {
			f.values[l.key] = l.value
		}
	}
	return f
}

// continues indica si la línea sigue en la siguiente: acaba en un número impar de barras.
func continues(s string) bool {
	return (len(s)-len(strings.TrimRight(s, `\`)))%2 == 1
}

// malformed indica si tiene un \u sin sus cuatro cifras.
func malformed(s string) bool {
	for i := 0; i+1 < len(s); i++ {
		if s[i] != '\\' {
			continue
		}
		if i++; s[i] != 'u' {
			continue
		}
		if i+5 > len(s) {
			return true
		}
		if _, err := strconv.ParseUint(s[i+1:i+5], 16, 16); err != nil {
			return true
		}
	}
	return false
}

// split separa clave y valor por el primer «=», «:» o espacio sin escapar.
func split(s string) (key, value string) {
	end := len(s)
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' {
			i++
			continue
		}
		if strings.IndexByte("=: \t\f", s[i]) >= 0 {
			end = i
			break
		}
	}
	key, rest := s[:end], strings.TrimLeft(s[end:], " \t\f")
	if rest != "" && (rest[0] == '=' || rest[0] == ':') {
		rest = strings.TrimLeft(rest[1:], " \t\f")
	}
	return key, rest
}

func unescape(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var out []uint16 // \uXXXX son unidades UTF-16: un emoji son dos seguidas
	for i := 0; i < len(s); {
		if s[i] != '\\' || i+1 == len(s) {
			r, size := utf8.DecodeRuneInString(s[i:])
			out = utf16.AppendRune(out, r)
			i += size
			continue
		}
		if s[i+1] == 'u' && i+6 <= len(s) {
			if n, err := strconv.ParseUint(s[i+2:i+6], 16, 16); err == nil {
				out = append(out, uint16(n))
				i += 6
				continue
			}
		}
		r, size := utf8.DecodeRuneInString(s[i+1:])
		if control := strings.IndexRune("tnrf", r); control >= 0 {
			r = rune("\t\n\r\f"[control])
		}
		out = utf16.AppendRune(out, r)
		i += 1 + size
	}
	return string(utf16.Decode(out))
}

// escape escribe un texto en ASCII puro, que cualquier versión de Minecraft lee igual.
func escape(s string, key bool) string {
	var b strings.Builder
	for i, r := range s {
		switch {
		case r == ' ' && (key || i == 0):
			b.WriteString(`\ `)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\t':
			b.WriteString(`\t`)
		case strings.ContainsRune(`\=:#!`, r):
			b.WriteByte('\\')
			b.WriteRune(r)
		case r < 0x20 || r > 0x7e:
			for _, unit := range utf16.Encode([]rune{r}) {
				fmt.Fprintf(&b, `\u%04x`, unit)
			}
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Get devuelve un valor.
func (f File) Get(key string) (string, bool) {
	value, ok := f.values[key]
	return value, ok
}

// Map devuelve todos los valores.
func (f File) Map() map[string]string {
	out := make(map[string]string, len(f.values))
	maps.Copy(out, f.values)
	return out
}

// With devuelve una copia con esos valores cambiados. Lo demás queda igual, también los
// comentarios; las claves nuevas van al final por orden alfabético.
func (f File) With(changes map[string]string) File {
	pending := maps.Clone(changes)
	last := map[string]int{}
	for i, l := range f.lines {
		last[l.key] = i
	}
	out := File{lines: make([]line, 0, len(f.lines)+len(changes))}
	for i, l := range f.lines {
		value, change := changes[l.key]
		switch {
		case l.key == "" || !change || (value == l.value && last[l.key] == i):
			out.lines = append(out.lines, l)
		case last[l.key] == i:
			out.lines = append(out.lines, entry(l.key, value))
		} // una repetida que se cambia desaparece: solo contaba la última
		delete(pending, l.key)
	}
	for _, key := range slices.Sorted(maps.Keys(pending)) {
		out.lines = append(out.lines, entry(key, pending[key]))
	}
	return out.indexed()
}

func entry(key, value string) line {
	return line{escape(key, true) + "=" + escape(value, false), key, value}
}

// Bytes devuelve el contenido del archivo.
func (f File) Bytes() []byte {
	var b bytes.Buffer
	for _, l := range f.lines {
		b.WriteString(l.raw)
		b.WriteByte('\n')
	}
	return b.Bytes()
}
