package template

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	maxStringValue = 512
	// Un secreto más corto no se podría tapar en la consola sin destrozar el texto.
	minSecret = 4
)

// Ámbitos de los huecos {{ambito.clave}}.
const (
	scopeVars     = "vars"
	scopePorts    = "ports"
	scopeLimits   = "limits"
	scopeInstance = "instance"
	scopeSys      = "sys"
)

var placeholderPattern = regexp.MustCompile(`\{\{\s*([a-z]+)\.([a-z0-9_]+)\s*\}\}`)

type ref struct{ scope, key string }

func (r ref) String() string { return "{{" + r.scope + "." + r.key + "}}" }

func placeholders(s string) []ref {
	var refs []ref
	for _, m := range placeholderPattern.FindAllStringSubmatch(s, -1) {
		refs = append(refs, ref{m[1], m[2]})
	}
	return refs
}

func (t *Template) hasRef(r ref) bool {
	switch r.scope {
	case scopeVars:
		_, ok := t.Variable(r.key)
		return ok
	case scopePorts:
		_, ok := t.Port(r.key)
		return ok
	case scopeLimits:
		return r.key == "ram_mb" || r.key == "cpu_percent"
	case scopeInstance:
		return r.key == "id" || r.key == "name"
	case scopeSys:
		return r.key == "colmena"
	}
	return false
}

// Coerce valida un valor (de YAML, JSON o la base de datos) y lo normaliza a
// string, int o bool.
func (x Variable) Coerce(value any) (any, error) {
	switch x.Type {
	case TypeInt:
		return x.coerceInt(value)
	case TypeBool:
		b, ok := value.(bool)
		if !ok {
			return nil, errors.New("debe ser verdadero o falso")
		}
		if x.Accept && !b {
			return nil, errAccept
		}
		return b, nil
	}
	s, ok := value.(string)
	if !ok {
		return nil, errors.New("debe ser un texto")
	}
	return x.coerceString(s)
}

var errAccept = errors.New("tienes que aceptarlo para continuar")

func (x Variable) coerceInt(value any) (any, error) {
	var n int
	switch v := value.(type) {
	case int:
		n = v
	case float64:
		if v != math.Trunc(v) || math.Abs(v) > math.MaxInt32 {
			return nil, errors.New("debe ser un número entero")
		}
		n = int(v)
	default:
		return nil, errors.New("debe ser un número entero")
	}
	if x.Min != nil && n < *x.Min {
		return nil, fmt.Errorf("el mínimo es %d", *x.Min)
	}
	if x.Max != nil && n > *x.Max {
		return nil, fmt.Errorf("el máximo es %d", *x.Max)
	}
	return n, nil
}

func (x Variable) coerceString(s string) (any, error) {
	// Un salto de línea permitiría colar claves nuevas en un archivo de configuración.
	if !utf8.ValidString(s) || strings.ContainsFunc(s, unicode.IsControl) {
		return nil, errors.New("no puede tener saltos de línea ni caracteres de control")
	}
	length := utf8.RuneCountInString(s)
	if length > maxStringValue {
		return nil, fmt.Errorf("el máximo es %d caracteres", maxStringValue)
	}
	if x.Type == TypeEnum {
		if !slices.Contains(x.Options, s) {
			return nil, fmt.Errorf("debe ser uno de: %s", strings.Join(x.Options, ", "))
		}
		return s, nil
	}
	if s == "" {
		if x.Required {
			return nil, errors.New("es obligatorio")
		}
		return s, nil
	}
	if x.Type == TypeSecret && length < minSecret {
		return nil, fmt.Errorf("el mínimo es %d caracteres", minSecret)
	}
	if x.Min != nil && length < *x.Min {
		return nil, fmt.Errorf("el mínimo es %d caracteres", *x.Min)
	}
	if x.Max != nil && length > *x.Max {
		return nil, fmt.Errorf("el máximo es %d caracteres", *x.Max)
	}
	if x.regex != nil && !x.regex.MatchString(s) {
		return nil, errors.New("no tiene el formato esperado")
	}
	return s, nil
}

// FieldError señala qué ajuste del usuario no es válido.
type FieldError struct {
	Field   string
	Message string
}

func (e *FieldError) Error() string { return e.Field + ": " + e.Message }

// ResolveVariables mezcla los valores del usuario con los valores por defecto y
// los valida. No modifica values.
func (t *Template) ResolveVariables(values map[string]any) (map[string]any, error) {
	for key := range values {
		if _, ok := t.Variable(key); !ok {
			return nil, &FieldError{"variables." + key, "esta plantilla no tiene esa variable"}
		}
	}
	out := make(map[string]any, len(t.Variables))
	for _, x := range t.Variables {
		value, given := values[x.Key]
		if !given {
			value = x.Default
		}
		if value == nil {
			if x.Accept {
				return nil, &FieldError{"variables." + x.Key, errAccept.Error()}
			}
			if x.Required {
				return nil, &FieldError{"variables." + x.Key, "es obligatorio"}
			}
			continue
		}
		clean, err := x.Coerce(value)
		if err != nil {
			return nil, &FieldError{"variables." + x.Key, err.Error()}
		}
		out[x.Key] = clean
	}
	return out, nil
}

// Render valida los valores y compone la línea que se envía a la consola.
func (c Command) Render(values map[string]any) (string, error) {
	params := &Template{Variables: c.Params}
	resolved, err := params.ResolveVariables(values)
	if err != nil {
		var fe *FieldError
		if errors.As(err, &fe) {
			return "", &FieldError{strings.Replace(fe.Field, "variables.", "args.", 1), fe.Message}
		}
		return "", err
	}
	return paramPattern.ReplaceAllStringFunc(c.Command, func(hole string) string {
		return formatValue(resolved[strings.Trim(hole, "{}")])
	}), nil
}

// Context reúne los valores que rellenan los huecos.
type Context struct {
	InstanceID   string
	InstanceName string
	Variables    map[string]any
	Ports        map[string]int
	Limits       Limits
	// ColmenaExe es la ruta de este ejecutable, para plantillas de demostración.
	ColmenaExe string
	// Loopback pide que el juego escuche solo en este equipo: delante está la portería.
	Loopback bool
	// RealIP pide además que el juego espere de la portería la dirección real de cada jugador.
	RealIP bool
}

// Expand rellena los huecos de un texto de la plantilla. Los valores se insertan
// tal cual y no se vuelven a interpretar.
func (t *Template) Expand(s string, c Context) (string, error) {
	var firstErr error
	out := placeholderPattern.ReplaceAllStringFunc(s, func(match string) string {
		m := placeholderPattern.FindStringSubmatch(match)
		value, err := t.lookup(ref{m[1], m[2]}, c)
		if err != nil && firstErr == nil {
			firstErr = err
		}
		return value
	})
	return out, firstErr
}

func (t *Template) lookup(r ref, c Context) (string, error) {
	if !t.hasRef(r) {
		return "", fmt.Errorf("%s no existe", r)
	}
	switch r.scope {
	case scopeVars:
		return formatValue(c.Variables[r.key]), nil
	case scopePorts:
		port, ok := c.Ports[r.key]
		if !ok {
			return "", fmt.Errorf("%s no tiene valor", r)
		}
		return strconv.Itoa(port), nil
	case scopeLimits:
		if r.key == "ram_mb" {
			return strconv.Itoa(c.Limits.RAMMB), nil
		}
		return strconv.Itoa(c.Limits.CPUPercent), nil
	case scopeInstance:
		if r.key == "id" {
			return c.InstanceID, nil
		}
		return c.InstanceName, nil
	}
	return c.ColmenaExe, nil
}

func formatValue(v any) string {
	switch v := v.(type) {
	case nil:
		return ""
	case string:
		return v
	case bool:
		return strconv.FormatBool(v)
	case int:
		return strconv.Itoa(v)
	}
	return fmt.Sprint(v)
}

// ExpandArg rellena un argumento del programa. Rechaza que un valor de texto del
// usuario convierta el argumento en una opción (-x) que la plantilla no escribió.
func (t *Template) ExpandArg(arg string, c Context) (string, error) {
	out, err := t.Expand(arg, c)
	if err != nil {
		return "", err
	}
	if strings.HasPrefix(arg, "{{") && strings.HasPrefix(out, "-") && t.startsWithText(arg) {
		return "", fmt.Errorf("el valor de %s no puede empezar por «-»", placeholders(arg)[0])
	}
	return out, nil
}

func (t *Template) startsWithText(arg string) bool {
	refs := placeholders(arg)
	if len(refs) == 0 {
		return false
	}
	if refs[0].scope == scopeInstance {
		return true
	}
	x, ok := t.Variable(refs[0].key)
	return refs[0].scope == scopeVars && ok && x.Type != TypeInt && x.Type != TypeBool
}

// SecretValues devuelve los valores secretos no vacíos, para ocultarlos en
// registros y consola.
func (t *Template) SecretValues(values map[string]any) []string {
	var secrets []string
	for _, x := range t.Variables {
		if s, ok := values[x.Key].(string); ok && x.Type == TypeSecret && s != "" {
			secrets = append(secrets, s)
		}
	}
	return secrets
}
