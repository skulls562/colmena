package players

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/mc/versions"
)

// ErrMismatch indica que el comando confirmado no es el que el catálogo construye. La API lo
// traduce a 409 command_mismatch.
var ErrMismatch = errors.New("el comando confirmado no coincide con el que se ejecutaría")

// Env es la situación en la que se prepara una acción.
type Env struct {
	// Phase es la fase de la instancia (PhaseRunning…).
	Phase string
	// OfflineMode es true si el servidor no comprueba las cuentas (online-mode=false).
	OfflineMode bool
	// Version es la del juego, si se sabe: algunas órdenes cambiaron de nombre.
	Version string
}

// Prepared es una acción validada, con el texto exacto de lo que se haría.
type Prepared struct {
	Action Action
	// Values son los parámetros ya limpios, todos presentes salvo los opcionales vacíos.
	Values map[string]string
	// Command es el texto exacto: una línea de consola, o la descripción del cambio.
	Command string
	// Danger indica que hay que confirmar mostrando Command.
	Danger  bool
	Warning string
}

// itemID no admite espacios, llaves ni saltos: nada que añada argumentos a la orden.
var itemID = regexp.MustCompile(`^([a-z0-9_.-]+:)?[a-z0-9_./-]+$`)

var intPattern = regexp.MustCompile(`^[0-9]{1,6}$`)

// Prepare valida una acción con sus parámetros y construye el comando exacto. No mira la fase de
// la instancia: eso lo dice Availability.
func Prepare(id string, params map[string]string, env Env) (Prepared, error) {
	a, ok := Lookup(id)
	if !ok {
		return Prepared{}, fault.Invalid("action", "esa acción no está en el catálogo")
	}
	for key := range params {
		if !slices.ContainsFunc(a.Params, func(p Param) bool { return p.Key == key }) {
			return Prepared{}, fault.Invalid("params."+key, "esta acción no usa ese dato")
		}
	}
	values := map[string]string{}
	for _, p := range a.Params {
		v, err := cleanValue(p, params[p.Key])
		if err != nil {
			return Prepared{}, err
		}
		if v != "" {
			values[p.Key] = v
		}
	}
	if a.ID == "tp" && values["player"] == values["target"] {
		return Prepared{}, fault.Invalid("params.target", "elige dos jugadores distintos")
	}
	template := a.Template
	// Desde 1.21.11 las reglas del mundo se escriben con guiones bajos.
	if a.ID == "keep_inventory" && env.Version != "" && versions.Compare(env.Version, "1.21.11") >= 0 {
		template = "gamerule keep_inventory {state}"
	}
	p := Prepared{Action: a, Values: values, Command: build(template, values)}
	p.Danger = a.Danger != nil && a.Danger(values)
	p.Warning = warning(a, values, env)
	return p, nil
}

func cleanValue(p Param, raw string) (string, error) {
	field := "params." + p.Key
	if raw == "" || (p.Type == TypeText && strings.TrimSpace(raw) == "") {
		if p.Optional {
			return "", nil
		}
		return "", fault.Invalid(field, "%s: falta este dato", p.Label)
	}
	switch p.Type {
	case TypePlayer:
		if !ValidName(raw) {
			return "", fault.Invalid(field, "%s: no es un nombre de Minecraft válido", p.Label)
		}
	case TypeEnum:
		if !slices.Contains(p.Options, raw) {
			return "", fault.Invalid(field, "%s: elige una opción de la lista", p.Label)
		}
	case TypeItem:
		if len(raw) > 100 || !itemID.MatchString(raw) {
			return "", fault.Invalid(field, "%s: escribe un id como minecraft:stone", p.Label)
		}
	case TypeInt:
		n, err := strconv.Atoi(raw)
		if !intPattern.MatchString(raw) || err != nil || n < p.Min || n > p.Max {
			return "", fault.Invalid(field, "%s: un número entre %d y %d", p.Label, p.Min, p.Max)
		}
	case TypeText:
		text, ok := OneLine(raw)
		if !ok {
			return "", fault.Invalid(field, "%s: una sola línea de texto normal, de hasta %d caracteres", p.Label, maxLine)
		}
		return text, nil
	}
	return raw, nil
}

// build rellena los {huecos} de la plantilla; un parámetro opcional vacío no deja espacios de más.
func build(template string, values map[string]string) string {
	var out []string
	for _, w := range strings.Fields(template) {
		if key, ok := strings.CutPrefix(w, "{"); ok && strings.HasSuffix(key, "}") && !strings.ContainsAny(key[:len(key)-1], "{}") {
			if v := values[strings.TrimSuffix(key, "}")]; v != "" { // un opcional que no se dio no deja hueco
				out = append(out, v)
			}
			continue
		}
		for key, v := range values {
			w = strings.ReplaceAll(w, "{"+key+"}", v)
		}
		out = append(out, w)
	}
	return strings.Join(out, " ")
}

const (
	offlineWarning = "El servidor tiene online-mode=false: cualquiera puede entrar con ese nombre, también con el de un operador."
	bedrockWarning = "Los jugadores de Bedrock (nombre con punto) necesitan «fwhitelist» de Floodgate, que Colmena todavía no usa: " +
		"esta orden no los deja entrar. Pendiente."
)

func warning(a Action, values map[string]string, env Env) string {
	switch {
	case env.OfflineMode && (a.ID == "op" || (a.ID == "whitelist_toggle" && values["state"] == "off")):
		return offlineWarning
	case env.OfflineMode && a.ID == "ban":
		return "Con online-mode=false se veta el nombre: podría volver con otro."
	case (a.ID == "whitelist_add" || a.ID == "whitelist_remove") && strings.HasPrefix(values["player"], "."):
		return bedrockWarning
	}
	return ""
}

var whyNot = map[string]string{
	PhaseStopped:  "El servidor está apagado: enciéndelo primero.",
	PhaseCrashed:  "El servidor se cayó: enciéndelo primero.",
	PhaseStarting: "Está arrancando; espera a que termine.",
	PhaseStopping: "Se está apagando; espera a que termine.",
	PhaseRunning:  "El servidor está encendido: apágalo primero.",
}

// Availability dice si una acción se puede hacer en una fase y, si no, por qué.
func Availability(a Action, phase string) (ok bool, why string) {
	if slices.Contains(a.When, phase) {
		return true, ""
	}
	if why, known := whyNot[phase]; known {
		if a.ID == "start" && phase == PhaseRunning {
			return false, "El servidor ya está encendido."
		}
		return false, why
	}
	return false, "Todavía no se sabe en qué estado está el servidor."
}

var phaseNames = map[string]string{
	PhaseRunning: "encendido", PhaseStarting: "arrancando", PhaseStopped: "apagado", PhaseCrashed: "caído", PhaseStopping: "apagándose",
}

// When describe en palabras cuándo está disponible una acción.
func When(a Action) string {
	var names []string
	for _, p := range []string{PhaseRunning, PhaseStarting, PhaseStopped, PhaseCrashed} {
		if slices.Contains(a.When, p) {
			names = append(names, phaseNames[p])
		}
	}
	if len(a.When) == len(anyPhase) {
		return "En cualquier momento"
	}
	switch len(names) {
	case 0:
		return ""
	case 1:
		return "Con el servidor " + names[0]
	}
	return "Con el servidor " + strings.Join(names[:len(names)-1], ", ") + " o " + names[len(names)-1]
}

// Confirm comprueba el comando que confirmó la persona. Las acciones peligrosas lo exigen idéntico;
// en las demás es opcional, pero si viene tiene que coincidir.
func (p Prepared) Confirm(confirmed string) error {
	switch {
	case confirmed == p.Command:
		return nil
	case confirmed == "" && !p.Danger:
		return nil
	}
	return fmt.Errorf("%w: %q", ErrMismatch, p.Command)
}

// View es una acción tal como la ve la interfaz.
type View struct {
	ID          string  `json:"id"`
	Group       string  `json:"group"`
	Title       string  `json:"title"`
	Description string  `json:"description"`
	Kind        Kind    `json:"kind"`
	Params      []Param `json:"params"`
	// Danger es true si la acción pide confirmar siempre; Conditional si solo con ciertos valores.
	Danger    bool   `json:"danger"`
	Admin     bool   `json:"admin_only"`
	When      string `json:"when"`
	Available bool   `json:"available"`
	WhyNot    string `json:"why_not,omitempty"`
}

// Describe presenta una acción para una fase.
func Describe(a Action, phase string) View {
	ok, why := Availability(a, phase)
	params := a.Params
	if params == nil {
		params = []Param{}
	}
	return View{
		ID: a.ID, Group: a.Group, Title: a.Title, Description: a.Description, Kind: a.Kind, Params: params,
		Danger: a.Danger != nil && dangerAlways(a), Admin: a.Admin, When: When(a), Available: ok, WhyNot: why,
	}
}

// dangerAlways es true si la acción pide confirmación con cualquier valor.
func dangerAlways(a Action) bool {
	if len(a.Params) == 0 {
		return a.Danger(nil)
	}
	for _, p := range a.Params {
		if p.Type == TypeEnum {
			for _, o := range p.Options {
				if !a.Danger(map[string]string{p.Key: o}) {
					return false
				}
			}
			return true
		}
	}
	return a.Danger(map[string]string{})
}
