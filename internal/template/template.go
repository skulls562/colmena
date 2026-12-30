// Package template define las plantillas de juego: qué se puede configurar, cómo
// se instala, cómo se arranca y cómo se interpreta su consola.
//
// Una plantilla es la única fuente de los comandos que Colmena ejecuta. Los valores
// del usuario solo rellenan huecos {{...}} ya declarados y nunca pasan por un shell.
package template

import (
	"regexp"
	"runtime"
)

// SchemaVersion es la versión del formato YAML que entiende este ejecutable.
const SchemaVersion = 1

// Template es una plantilla ya validada. Trátala como inmutable.
type Template struct {
	Schema      int              `yaml:"schema"`
	ID          string           `yaml:"id"`
	Version     string           `yaml:"version"`
	Name        string           `yaml:"name"`
	Description string           `yaml:"description"`
	Cover       string           `yaml:"cover"`
	Category    string           `yaml:"category"`
	Variables   []Variable       `yaml:"variables"`
	Ports       []Port           `yaml:"ports"`
	Limits      Limits           `yaml:"limits"`
	Restart     Restart          `yaml:"restart"`
	Start       map[string]Start `yaml:"start"`
	Console     Console          `yaml:"console"`
	Stop        Stop             `yaml:"stop"`
	Install     []Step           `yaml:"install"`
	Commands    []Command        `yaml:"commands"`
	Backup      Backup           `yaml:"backup"`

	patterns Patterns
}

// Variable es un ajuste que el usuario puede cambiar.
type Variable struct {
	Key         string   `yaml:"key"`
	Label       string   `yaml:"label"`
	Description string   `yaml:"description"`
	Type        string   `yaml:"type"`
	Default     any      `yaml:"default"`
	Required    bool     `yaml:"required"`
	Min         *int     `yaml:"min"`
	Max         *int     `yaml:"max"`
	Pattern     string   `yaml:"pattern"`
	Options     []string `yaml:"options"`
	// Accept marca unas condiciones (bool): sin aceptarlas no hay instancia.
	Accept bool `yaml:"accept"`
	// Memory marca la memoria que se da a un juego en Java (int): cuenta para los límites de cada cuenta.
	Memory bool `yaml:"memory"`
	// Trusted es una opción que cambia cómo se ejecuta el programa: solo la toca quien administra el equipo.
	Trusted bool `yaml:"trusted"`

	regex *regexp.Regexp
}

// Tipos de variable.
const (
	TypeString = "string"
	TypeInt    = "int"
	TypeBool   = "bool"
	TypeEnum   = "enum"
	TypeSecret = "secret"
)

// Port es un puerto de red que usa el juego.
type Port struct {
	Key      string `yaml:"key"`
	Label    string `yaml:"label"`
	Protocol string `yaml:"protocol"`
	Default  int    `yaml:"default"`
}

// Protocolos de puerto.
const (
	ProtocolTCP  = "tcp"
	ProtocolUDP  = "udp"
	ProtocolBoth = "both"
)

// Limits son los recursos máximos. Cero significa sin límite.
type Limits struct {
	RAMMB      int `yaml:"ram_mb" json:"ram_mb"`
	CPUPercent int `yaml:"cpu_percent" json:"cpu_percent"`
}

// Restart es la política de reintento tras una caída.
type Restart struct {
	Enabled     bool `yaml:"enabled" json:"enabled"`
	MaxAttempts int  `yaml:"max_attempts" json:"max_attempts"`
	DelayS      int  `yaml:"delay_s" json:"delay_s"`
}

// Start describe el proceso que se lanza en un sistema operativo.
type Start struct {
	Command string `yaml:"command"`
	// Provider, en vez de Command, deja que el proveedor de install elija el programa y sus
	// opciones. Args va detrás.
	Provider string            `yaml:"provider"`
	Args     []string          `yaml:"args"`
	Env      map[string]string `yaml:"env"`
	Workdir  string            `yaml:"workdir"`
}

// Console contiene las expresiones regulares que interpretan la salida.
type Console struct {
	Ready      string            `yaml:"ready"`
	Join       string            `yaml:"join"`
	Leave      string            `yaml:"leave"`
	Chat       string            `yaml:"chat"`
	Metrics    []string          `yaml:"metrics"`
	Level      string            `yaml:"level"`
	Levels     map[string]string `yaml:"levels"`
	MaxPlayers string            `yaml:"max_players"`
}

// Patterns es la versión compilada de Console. Un patrón nil no se usa.
type Patterns struct {
	Ready, Join, Leave, Chat, Level *regexp.Regexp
	Metrics                         []*regexp.Regexp
	Levels                          map[string]string
}

// Stop describe la parada limpia: un comando de consola o una señal.
type Stop struct {
	Command  string `yaml:"command"`
	Signal   string `yaml:"signal"`
	TimeoutS int    `yaml:"timeout_s"`
}

// SignalInterrupt equivale a pulsar Ctrl+C en la consola del juego.
const SignalInterrupt = "interrupt"

// Step es un paso de instalación. Solo uno de los campos está presente.
type Step struct {
	Download *Download `yaml:"download"`
	Extract  *Extract  `yaml:"extract"`
	Write    *Write    `yaml:"write"`
	Provider *Provider `yaml:"provider"`
}

// Download descarga un archivo y comprueba su huella SHA-256.
type Download struct {
	URL    string `yaml:"url"`
	SHA256 string `yaml:"sha256"`
	Dest   string `yaml:"dest"`
	MaxMB  int    `yaml:"max_mb"`
}

// Extract descomprime un zip que ya está dentro de la instancia.
type Extract struct {
	Src  string `yaml:"src"`
	Dest string `yaml:"dest"`
}

// Write escribe un archivo de texto con huecos {{...}}.
type Write struct {
	Dest    string `yaml:"dest"`
	Content string `yaml:"content"`
	// EachStart reescribe el archivo en cada encendido, para que los cambios de
	// variables se apliquen. Si es false solo se escribe al instalar.
	EachStart bool `yaml:"each_start"`
}

// Command es un comando de consola que las tareas programadas pueden enviar. Fuera de esta
// lista no hay comandos automáticos.
type Command struct {
	Key         string `yaml:"key"`
	Label       string `yaml:"label"`
	Description string `yaml:"description"`
	// Command es la línea, con un hueco {clave} por parámetro.
	Command string     `yaml:"command"`
	Params  []Variable `yaml:"params"`
}

// Backup describe cómo copiar los datos del juego.
type Backup struct {
	// Format es tar.zst (por defecto) o zip.
	Format string `yaml:"format"`
	// Exclude son patrones que nunca se copian (ver el paquete glob).
	Exclude []string `yaml:"exclude"`
	// Before se envía, en orden, antes de copiar con el juego encendido; After, siempre al
	// terminar.
	Before []Hook   `yaml:"before"`
	After  []string `yaml:"after"`
}

// Hook es un comando de consola y la línea que confirma que terminó.
type Hook struct {
	Command string `yaml:"command"`
	Wait    string `yaml:"wait"`
	// Fail es la línea que dice que no se pudo, para no agotar la espera.
	Fail     string `yaml:"fail"`
	TimeoutS int    `yaml:"timeout_s"`

	wait, fail *regexp.Regexp
}

// Confirms indica si una línea de consola confirma el comando. Sin patrón no hay que esperar.
func (h Hook) Confirms(line string) bool { return h.wait == nil || h.wait.MatchString(line) }

// Rejects indica si una línea de consola dice que el comando no funcionó.
func (h Hook) Rejects(line string) bool { return h.fail != nil && h.fail.MatchString(line) }

// Patterns devuelve los patrones de consola compilados.
func (t *Template) Patterns() Patterns { return t.patterns }

// StartFor devuelve el arranque para un sistema operativo ("windows", "linux");
// si no hay uno propio usa "default".
func (t *Template) StartFor(goos string) (Start, bool) {
	if s, ok := t.Start[goos]; ok {
		return s, true
	}
	s, ok := t.Start["default"]
	return s, ok
}

// Supported indica si la plantilla arranca en este sistema operativo.
func (t *Template) Supported() bool {
	_, ok := t.StartFor(runtime.GOOS)
	return ok
}

// Variable busca una variable por su clave.
func (t *Template) Variable(key string) (Variable, bool) {
	for _, v := range t.Variables {
		if v.Key == key {
			return v, true
		}
	}
	return Variable{}, false
}

// Command busca un comando permitido por su clave.
func (t *Template) Command(key string) (Command, bool) {
	for _, c := range t.Commands {
		if c.Key == key {
			return c, true
		}
	}
	return Command{}, false
}

// Port busca un puerto por su clave.
func (t *Template) Port(key string) (Port, bool) {
	for _, p := range t.Ports {
		if p.Key == key {
			return p, true
		}
	}
	return Port{}, false
}
