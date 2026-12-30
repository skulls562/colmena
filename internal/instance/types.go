// Package instance gestiona los servidores de juego: su configuración, su ciclo de
// vida y su consola.
package instance

import (
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/skulls562/colmena/internal/console"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/template"
)

// State es la situación de una instancia.
type State string

// Estados posibles.
const (
	StateStopped  State = "stopped"
	StateStarting State = "starting"
	StateRunning  State = "running"
	StateStopping State = "stopping"
	StateCrashed  State = "crashed"
)

// InstallStatus es la situación de la instalación.
type InstallStatus string

// Situaciones de instalación.
const (
	InstallPending    InstallStatus = "pending"
	InstallInstalling InstallStatus = "installing"
	InstallReady      InstallStatus = "ready"
	InstallFailed     InstallStatus = "failed"
)

var (
	invalid     = fault.Invalid
	conflict    = fault.Conflict
	errNotFound = fault.NotFound("la instancia no existe")
)

// ErrNotFound es lo que se contesta de una instancia que no existe, o que quien pregunta no puede ver.
var ErrNotFound = errNotFound

// CodedText guarda una clave de traducción y sus parámetros opcionales.
type CodedText struct {
	Code   string            `json:"code,omitempty"`
	Params map[string]string `json:"params,omitempty"`
}

// Install describe el avance de la instalación.
type Install struct {
	Status      InstallStatus     `json:"status"`
	Step        string            `json:"step"`
	StepCode    string            `json:"step_code,omitempty"`
	StepParams  map[string]string `json:"step_params,omitempty"`
	Error       string            `json:"error"`
	ErrorCode   string            `json:"error_code,omitempty"`
	ErrorParams map[string]string `json:"error_params,omitempty"`
}

// Config es lo que se guarda de una instancia.
type Config struct {
	Name            string           `json:"name"`
	Template        string           `json:"template"`
	TemplateVersion string           `json:"template_version"`
	Variables       map[string]any   `json:"variables"`
	Ports           map[string]int   `json:"ports"`
	Limits          template.Limits  `json:"limits"`
	Restart         template.Restart `json:"restart"`
	Autostart       bool             `json:"autostart"`
	Tags            []string         `json:"tags"`
	// Timezone es la zona de las tareas programadas; vacía usa la del sistema.
	Timezone string  `json:"timezone,omitempty"`
	Install  Install `json:"install"`
	// Gate es la portería, si la tiene.
	Gate Gate `json:"gate,omitzero"`
	// Wake es «encender cuando alguien intenta entrar».
	Wake Wake `json:"wake,omitzero"`
	// Off indica que una persona la apagó: no atiende su puerto hasta que se encienda o se duerma.
	Off bool `json:"off,omitempty"`
	// Listen es la dirección para los jugadores del último encendido; vacía, todas.
	Listen string `json:"listen,omitempty"`
	// Dir es su carpeta si no está en la de datos de Colmena; Move, una mudanza sin terminar.
	Dir  string `json:"dir,omitempty"`
	Move Move   `json:"move,omitzero"`
}

// Gate es la portería de una instancia: con ella, el puerto de los jugadores lo abre Colmena y el
// juego escucha solo en este equipo, en otro puerto.
type Gate struct {
	On bool `json:"on"`
	// Port es el puerto del juego en este equipo. Está reservado mientras On.
	Port int `json:"port"`
	// RealIP pide que el juego vea la dirección real de cada jugador, si su software lo admite.
	RealIP bool `json:"real_ip,omitempty"`
}

// Input son los cambios que pide un usuario. Un campo nil no se toca.
type Input struct {
	// Owner es la cuenta dueña al crearla; la pone la API, nunca quien pide.
	Owner     string            `json:"-"`
	Name      *string           `json:"name"`
	Template  *string           `json:"template"`
	Variables map[string]any    `json:"variables"`
	Ports     map[string]int    `json:"ports"`
	Limits    *template.Limits  `json:"limits"`
	Restart   *template.Restart `json:"restart"`
	Autostart *bool             `json:"autostart"`
	Tags      *[]string         `json:"tags"`
	Timezone  *string           `json:"timezone"`
	// Dir es la carpeta elegida al crearla; vacía, una nueva en la de los servidores.
	Dir *string `json:"dir"`
}

// needsStopped indica si el cambio solo puede aplicarse con la instancia apagada.
func (in Input) needsStopped() bool {
	return in.Variables != nil || in.Ports != nil || in.Limits != nil
}

const (
	maxName    = 60
	maxTags    = 10
	maxTag     = 24
	maxCommand = 500
	// portSearch es cuántos puertos se prueban al buscar uno libre.
	portSearch = 1000
)

func cleanName(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" || utf8.RuneCountInString(s) > maxName {
		return "", invalid("name", "el nombre debe tener entre 1 y %d caracteres", maxName)
	}
	if !utf8.ValidString(s) || strings.ContainsFunc(s, unicode.IsControl) {
		return "", invalid("name", "el nombre tiene caracteres no permitidos")
	}
	return s, nil
}

func cleanTags(tags []string) ([]string, error) {
	out := []string{}
	for _, tag := range tags {
		tag = strings.TrimSpace(tag)
		if tag == "" || utf8.RuneCountInString(tag) > maxTag || strings.ContainsFunc(tag, unicode.IsControl) {
			return nil, invalid("tags", "cada etiqueta debe tener entre 1 y %d caracteres", maxTag)
		}
		if !slices.Contains(out, tag) {
			out = append(out, tag)
		}
	}
	if len(out) > maxTags {
		return nil, invalid("tags", "máximo %d etiquetas", maxTags)
	}
	return out, nil
}

// loadZone busca una zona horaria por su nombre IANA; vacía es la del sistema.
func loadZone(name string) (*time.Location, error) {
	if name == "" {
		return time.Local, nil
	}
	loc, err := time.LoadLocation(name)
	if err != nil || name == "Local" {
		return nil, invalid("timezone", "zona horaria desconocida; usa un nombre como America/Bogota")
	}
	return loc, nil
}

func cleanCommand(text string) (string, error) {
	text = strings.TrimSpace(text)
	if text == "" || utf8.RuneCountInString(text) > maxCommand {
		return "", invalid("text", "el comando debe tener entre 1 y %d caracteres", maxCommand)
	}
	// Un salto de línea colaría un segundo comando sin dejar rastro propio en la auditoría.
	if !utf8.ValidString(text) || strings.ContainsFunc(text, unicode.IsControl) {
		return "", invalid("text", "el comando debe ser una sola línea sin caracteres de control")
	}
	return text, nil
}

// PortView es un puerto tal como se muestra.
type PortView struct {
	Key      string `json:"key"`
	Label    string `json:"label"`
	Protocol string `json:"protocol"`
	Port     int    `json:"port"`
}

// TemplateRef identifica la plantilla de una instancia.
type TemplateRef struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Version string `json:"version"`
}

// View es una foto de una instancia, sin valores secretos.
type View struct {
	ID       string      `json:"id"`
	Name     string      `json:"name"`
	Template TemplateRef `json:"template"`
	Cover    string      `json:"cover"`
	Category string      `json:"category"`
	State    State       `json:"state"`
	// Asleep es apagada con su puerto atendido; CanSleep, que admite ponerse así.
	Asleep    bool             `json:"asleep"`
	CanSleep  bool             `json:"can_sleep"`
	Install   Install          `json:"install"`
	Ports     []PortView       `json:"ports"`
	Limits    template.Limits  `json:"limits"`
	Restart   template.Restart `json:"restart"`
	Autostart bool             `json:"autostart"`
	Tags      []string         `json:"tags"`
	Timezone  string           `json:"timezone"`
	// Zone es la zona con la que de verdad corren sus tareas: la suya o, sin ella, la de este equipo.
	Zone            string            `json:"zone"`
	Variables       map[string]any    `json:"variables"`
	SecretsSet      []string          `json:"secrets_set"`
	Dir             string            `json:"dir,omitempty"`
	StartedAt       *time.Time        `json:"started_at"`
	ExitCode        *int              `json:"exit_code"`
	LastError       string            `json:"last_error"`
	LastErrorCode   string            `json:"last_error_code,omitempty"`
	LastErrorParams map[string]string `json:"last_error_params,omitempty"`
	Metrics         *console.Metrics  `json:"metrics"`
	Players         []string          `json:"players"`
	Warnings        []string          `json:"warnings"`
	WarningCodes    []CodedText       `json:"warning_codes,omitempty"`
	CreatedAt       time.Time         `json:"created_at"`
	UpdatedAt       time.Time         `json:"updated_at"`
	// Caps son las áreas de quien pregunta en esta instancia y Access, hasta dónde llega en ella: viewer, operator,
	// editor u owner. SharedBy es quién se la comparte; vacío si es suya. Las pone la API.
	Caps     []string `json:"caps,omitempty"`
	Access   string   `json:"access,omitempty"`
	SharedBy string   `json:"shared_by,omitempty"`
}
