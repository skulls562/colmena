package props

import (
	"cmp"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/mc/versions"
	"github.com/skulls562/colmena/internal/safepath"
)

const (
	maxValue = 4096
	// maxUnknown es cuántos ajustes ajenos al catálogo se enseñan.
	maxUnknown = 200
	// hidden sustituye a una clave al enseñar el archivo.
	hidden = "***"
	// namesSince es la versión desde la que la dificultad y el modo se escriben por su nombre;
	// antes eran números.
	namesSince = "1.14"
	// Desde esta versión la lista blanca viene encendida.
	whitelistKey, whitelistSince = "white-list", "26.3"
)

var (
	keyPattern  = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{0,60}$`)
	sha1Pattern = regexp.MustCompile(`^([a-fA-F0-9]{40})?$`)

	// Orden de los números antiguos.
	numbered = map[string][]string{
		"difficulty": {"peaceful", "easy", "normal", "hard"},
		"gamemode":   {"survival", "creative", "adventure", "spectator"},
	}
)

func folderName(value string) string {
	if clean, err := safepath.Clean(value); err != nil || clean != value || clean == "." || strings.Contains(clean, "/") {
		return "debe ser el nombre de una carpeta, sin rutas"
	}
	return ""
}

func sha1Sum(value string) string {
	if !sha1Pattern.MatchString(value) {
		return "deben ser 40 cifras hexadecimales"
	}
	return ""
}

// Known busca un ajuste del catálogo.
func Known(key string) (Setting, bool) {
	i := slices.IndexFunc(catalog, func(s Setting) bool { return s.Key == key })
	if i < 0 {
		return Setting{}, false
	}
	return catalog[i], true
}

func (s Setting) applies(mc string) bool {
	return (s.Since == "" || versions.Compare(mc, s.Since) >= 0) && (s.Until == "" || versions.Compare(mc, s.Until) <= 0)
}

// Settings devuelve los ajustes que tiene una versión y, detrás, los que haya en el archivo y
// Colmena no conozca (los añaden algunos mods y versiones nuevas).
func Settings(mc string, f File) []Setting {
	present := f.Map()
	var out []Setting
	for _, s := range catalog {
		if _, ok := present[s.Key]; ok || s.applies(mc) {
			out = append(out, s)
		}
		delete(present, s.Key)
	}
	unknown := slices.Sorted(maps.Keys(present))
	for _, key := range unknown[:min(len(unknown), maxUnknown)] {
		out = append(out, Setting{
			Key: key, Label: key, Description: "Colmena no conoce este ajuste; consulta la documentación de tu servidor.", Type: TypeString,
			Secret: looksSecret(key),
		})
	}
	return out
}

// looksSecret detecta claves en ajustes que no están en el catálogo.
func looksSecret(key string) bool {
	return slices.ContainsFunc([]string{"password", "secret", "token"}, func(w string) bool { return strings.Contains(strings.ToLower(key), w) })
}

func isSecret(key string) bool {
	if s, ok := Known(key); ok {
		return s.Secret
	}
	return looksSecret(key)
}

// IsSecret indica si el ajuste guarda una clave o secreto.
func IsSecret(key string) bool { return isSecret(key) }

// AdminOnly indica si cambiar el ajuste exige ser el dueño del servidor: seguridad, acceso, red,
// consolas/puertos externos, claves o ajustes desconocidos.
func AdminOnly(key string) bool {
	s, known := Known(key)
	if !known {
		return true
	}
	return s.Admin || s.Secret
}

// DefaultFor es el valor que usa esa versión de Minecraft si no se escribe otro.
func (s Setting) DefaultFor(mc string) string {
	if s.Key == whitelistKey && versions.Compare(mc, whitelistSince) >= 0 {
		return "true"
	}
	return s.Default
}

// Value devuelve el valor de un ajuste, o el que usa Minecraft si no está escrito. Traduce los
// números de las versiones antiguas a nombres.
func (f File) Value(mc, key string) string {
	value, ok := f.Get(key)
	if !ok {
		s, _ := Known(key)
		return s.DefaultFor(mc)
	}
	if names := numbered[key]; names != nil {
		if n, err := strconv.Atoi(value); err == nil && n >= 0 && n < len(names) {
			return names[n]
		}
		return strings.ToLower(value)
	}
	return value
}

// Encode escribe un valor como lo entiende esa versión de Minecraft.
func Encode(mc, key, value string) string {
	if n := slices.Index(numbered[key], value); n >= 0 && versions.Compare(mc, namesSince) < 0 {
		return strconv.Itoa(n)
	}
	return value
}

// Change valida unos cambios y devuelve el archivo nuevo y las claves que cambian de verdad. Se
// puede mandar el conjunto entero: lo que sigue igual ni se comprueba ni se escribe.
func Change(mc string, f File, changes map[string]string) (File, []string, error) {
	encoded := map[string]string{}
	for _, key := range slices.Sorted(maps.Keys(changes)) {
		value := changes[key]
		_, known := Known(key)
		if _, present := f.Get(key); (known || present) && !isSecret(key) && value == f.Value(mc, key) {
			continue
		}
		if err := check(f, key, value); err != nil {
			return File{}, nil, err
		}
		if s, _ := Known(key); known && !s.applies(mc) {
			// Escribirlo no haría nada, y quien lo cambia creería que sí.
			if _, present := f.Get(key); !present {
				return File{}, nil, fault.Invalid("properties."+key, "Minecraft %s no tiene ese ajuste en %s", mc, FileName)
			}
		}
		if old, present := f.Get(key); !present || value != old {
			encoded[key] = Encode(mc, key, value)
		}
	}
	return f.With(encoded), slices.Sorted(maps.Keys(encoded)), nil
}

func check(f File, key, value string) error {
	bad := func(format string, args ...any) error { return fault.Invalid("properties."+key, format, args...) }
	s, known := Known(key)
	if _, present := f.Get(key); !known && !present {
		return bad("ese ajuste no existe")
	}
	if !known && !keyPattern.MatchString(key) {
		return bad("ese ajuste no se puede cambiar aquí")
	}
	if s.Locked != "" {
		return bad("%s", s.Locked)
	}
	if s.Lines && strings.Count(value, "\n") <= 1 {
		value = strings.Replace(value, "\n", "", 1)
	}
	if !utf8.ValidString(value) || len(value) > maxValue || strings.ContainsFunc(value, func(r rune) bool { return !unicode.IsPrint(r) }) {
		return bad("tiene caracteres no permitidos o es demasiado largo")
	}
	if strings.HasSuffix(value, `\`) {
		return bad("no puede acabar en una barra invertida")
	}
	switch cmp.Or(s.Type, TypeString) {
	case TypeBool:
		if value != "true" && value != "false" {
			return bad("debe ser true o false")
		}
	case TypeInt:
		n, err := strconv.Atoi(value)
		if err != nil || strconv.Itoa(n) != value {
			return bad("debe ser un número entero")
		}
		if n < s.Min || n > s.Max {
			return bad("debe estar entre %d y %d", s.Min, s.Max)
		}
	case TypeEnum:
		if !slices.Contains(s.Options, value) {
			return bad("debe ser uno de: %s", strings.Join(s.Options, ", "))
		}
	}
	if s.check != nil {
		if problem := s.check(value); problem != "" {
			return bad("%s", problem)
		}
	}
	return nil
}

// HideSecrets tapa las claves de un .properties para quien no debe verlas, también las
// repetidas y las que están en un comentario.
func HideSecrets(content string) string {
	f := Parse([]byte(content))
	hid := false
	for i, l := range f.lines {
		note := ""
		if l.key == "" { // puede ser un ajuste desactivado con #
			text := strings.TrimLeft(l.raw, " \t\f#!")
			key, value := split(text)
			l.key, l.value, note = unescape(key), value, "#"
		}
		if l.value != "" && isSecret(l.key) {
			f.lines[i] = line{raw: note + entry(l.key, hidden).raw}
			hid = true
		}
	}
	if !hid {
		return content
	}
	return string(f.Bytes())
}

// Public devuelve los valores que se pueden enseñar. Las claves no están: así, guardar de vuelta
// el conjunto entero no las borra.
func Public(mc string, f File) map[string]string {
	out := map[string]string{}
	for _, s := range Settings(mc, f) {
		if !s.Secret {
			out[s.Key] = f.Value(mc, s.Key)
		}
	}
	return out
}
