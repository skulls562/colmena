// Package schedule ejecuta tareas programadas: por intervalo, por reloj o cuando pasa algo
// en una instancia. No sabe nada de ningún juego: los sucesos y los comandos permitidos los
// define cada plantilla.
package schedule

import (
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/mc/restart"
	"github.com/skulls562/colmena/internal/template"
)

// Tipos de disparador.
const (
	TriggerInterval = "interval"
	TriggerCron     = "cron"
	TriggerEvent    = "event"
)

// Acciones de un paso.
const (
	ActionStart   = "start"
	ActionStop    = "stop"
	ActionRestart = "restart"
	ActionBackup  = "backup"
	ActionCommand = "command"
	ActionWait    = "wait"
	ActionNotify  = "notify"
	// ActionSmart apaga o reinicia avisando en el chat o cuando no quede nadie (ver restart).
	ActionSmart = "smart_restart"
)

// Qué hacer con una ejecución que no se hizo porque Colmena estaba apagada.
const (
	MissedSkip = "skip"
	MissedRun  = "run_once"
)

const (
	maxName       = 60
	maxSteps      = 20
	maxSchedules  = 50
	minInterval   = 60
	maxInterval   = 30 * 24 * 3600
	maxWait       = 3600
	maxPattern    = 200
	maxMessage    = 1000
	minCooldown   = 5
	maxCooldown   = 24 * 3600
	defCooldown   = 30
	maxRetries    = 5
	defRetryDelay = 30
	maxRetryDelay = 3600
)

// Trigger dice cuándo se ejecuta.
type Trigger struct {
	Type   string `json:"type"`
	EveryS int    `json:"every_s,omitempty"`
	// Cron usa la zona horaria de la instancia, o la del sistema si no tiene.
	Cron  string             `json:"cron,omitempty"`
	Event instance.EventKind `json:"event,omitempty"`
	// Pattern es la expresión regular que se busca en la consola con event: console.
	Pattern   string `json:"pattern,omitempty"`
	CooldownS int    `json:"cooldown_s,omitempty"`
}

// Step es una acción. Se hacen en orden y cada una espera a que la anterior termine.
type Step struct {
	Action string `json:"action"`
	// Command es la clave de un comando de la plantilla, con sus valores en Args.
	Command string         `json:"command,omitempty"`
	Args    map[string]any `json:"args,omitempty"`
	Seconds int            `json:"seconds,omitempty"`
	// Webhook es el id de un aviso configurado por un administrador.
	Webhook string `json:"webhook,omitempty"`
	Message string `json:"message,omitempty"`
	// Restart es cómo se hace un smart_restart; sin él, con una cuenta atrás de un minuto.
	Restart *restart.Options `json:"restart,omitempty"`
}

// Retry repite el paso que falla.
type Retry struct {
	MaxAttempts int `json:"max_attempts"`
	DelayS      int `json:"delay_s"`
}

// Input son los datos que manda un usuario. nil deja lo que hay.
type Input struct {
	Name    *string  `json:"name"`
	Enabled *bool    `json:"enabled"`
	Trigger *Trigger `json:"trigger"`
	Steps   *[]Step  `json:"steps"`
	Retry   *Retry   `json:"retry"`
	Missed  *string  `json:"missed"`
}

// Schedule es una tarea programada. Su JSON es parte del contrato de la API.
type Schedule struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	Enabled   bool       `json:"enabled"`
	Trigger   Trigger    `json:"trigger"`
	Steps     []Step     `json:"steps"`
	Retry     Retry      `json:"retry"`
	Missed    string     `json:"missed"`
	NextRunAt *time.Time `json:"next_run_at"`
	Running   bool       `json:"running"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
}

// Estados de una ejecución.
const (
	RunRunning  = "running"
	RunOK       = "ok"
	RunFailed   = "failed"
	RunCanceled = "canceled"
	RunSkipped  = "skipped"
)

// Motivos de una ejecución que no son un tipo de disparador.
const (
	CauseManual = "manual"
	CauseMissed = "missed"
)

// Run es una ejecución.
type Run struct {
	ID     int64  `json:"id"`
	Cause  string `json:"cause"`
	Status string `json:"status"`
	// Step es el paso en curso, o el último que se intentó, empezando por 0.
	Step        int               `json:"step"`
	Attempts    int               `json:"attempts"`
	Error       string            `json:"error"`
	ErrorCode   string            `json:"error_code,omitempty"`
	ErrorParams map[string]string `json:"error_params,omitempty"`
	User        string            `json:"user"`
	StartedAt   time.Time         `json:"started_at"`
	FinishedAt  *time.Time        `json:"finished_at"`
}

// rule es un disparador ya compilado.
type rule struct {
	cron    *cron
	pattern *regexp.Regexp
}

// apply mezcla los cambios y valida el resultado completo.
func apply(s Schedule, in Input, tpl *template.Template, hasWebhook func(string) bool) (Schedule, rule, error) {
	if in.Name != nil {
		s.Name = strings.TrimSpace(*in.Name)
	}
	if in.Enabled != nil {
		s.Enabled = *in.Enabled
	}
	if in.Trigger != nil {
		s.Trigger = *in.Trigger
	}
	if in.Steps != nil {
		s.Steps = slices.Clone(*in.Steps)
	}
	if in.Retry != nil {
		s.Retry = *in.Retry
	}
	if in.Missed != nil {
		s.Missed = *in.Missed
	}
	if s.Name == "" || !utf8.ValidString(s.Name) || utf8.RuneCountInString(s.Name) > maxName || strings.ContainsFunc(s.Name, unicode.IsControl) {
		return s, rule{}, fault.Invalid("name", "el nombre debe tener entre 1 y %d caracteres", maxName)
	}
	if s.Missed != MissedSkip && s.Missed != MissedRun {
		return s, rule{}, fault.Invalid("missed", "debe ser skip o run_once")
	}
	if s.Retry.DelayS == 0 {
		s.Retry.DelayS = defRetryDelay
	}
	if s.Retry.MaxAttempts < 0 || s.Retry.MaxAttempts > maxRetries || s.Retry.DelayS < 1 || s.Retry.DelayS > maxRetryDelay {
		return s, rule{}, fault.Invalid("retry", "max_attempts debe estar entre 0 y %d, y delay_s entre 1 y %d", maxRetries, maxRetryDelay)
	}
	r, err := s.Trigger.compile(tpl)
	if err != nil {
		return s, rule{}, err
	}
	if len(s.Steps) == 0 || len(s.Steps) > maxSteps {
		return s, rule{}, fault.Invalid("steps", "pon entre 1 y %d pasos", maxSteps)
	}
	for _, step := range s.Steps {
		if err := step.validate(s, tpl, hasWebhook); err != nil {
			return s, rule{}, err
		}
	}
	return s, r, nil
}

func (t *Trigger) compile(tpl *template.Template) (rule, error) {
	switch t.Type {
	case TriggerInterval:
		if t.Cron != "" || t.Event != "" || t.Pattern != "" || t.CooldownS != 0 {
			return rule{}, fault.Invalid("trigger", "con type: interval solo se usa every_s")
		}
		if t.EveryS < minInterval || t.EveryS > maxInterval {
			return rule{}, fault.Invalid("trigger.every_s", "debe estar entre %d y %d segundos", minInterval, maxInterval)
		}
		return rule{}, nil
	case TriggerCron:
		if t.EveryS != 0 || t.Event != "" || t.Pattern != "" || t.CooldownS != 0 {
			return rule{}, fault.Invalid("trigger", "con type: cron solo se usa cron")
		}
		c, err := parseCron(t.Cron)
		if err != nil {
			return rule{}, fault.Invalid("trigger.cron", "%v", err)
		}
		return rule{cron: c}, nil
	case TriggerEvent:
		return t.compileEvent(tpl)
	}
	return rule{}, fault.Invalid("trigger.type", "debe ser interval, cron o event")
}

func (t *Trigger) compileEvent(tpl *template.Template) (rule, error) {
	if t.Cron != "" || t.EveryS != 0 {
		return rule{}, fault.Invalid("trigger", "con type: event se usan event, pattern y cooldown_s")
	}
	if t.CooldownS == 0 {
		t.CooldownS = defCooldown
	}
	if t.CooldownS < minCooldown || t.CooldownS > maxCooldown {
		return rule{}, fault.Invalid("trigger.cooldown_s", "debe estar entre %d y %d segundos", minCooldown, maxCooldown)
	}
	if !slices.Contains(Events(tpl), t.Event) {
		return rule{}, fault.Invalid("trigger.event", "esta plantilla no tiene ese suceso")
	}
	if t.Event != instance.EventLine {
		if t.Pattern != "" {
			return rule{}, fault.Invalid("trigger.pattern", "solo se usa con event: console")
		}
		return rule{}, nil
	}
	re, err := regexp.Compile(t.Pattern)
	switch {
	case t.Pattern == "" || len(t.Pattern) > maxPattern:
		return rule{}, fault.Invalid("trigger.pattern", "debe tener entre 1 y %d caracteres", maxPattern)
	case err != nil:
		return rule{}, fault.Invalid("trigger.pattern", "la expresión regular no es válida")
	case re.MatchString(""):
		return rule{}, fault.Invalid("trigger.pattern", "ese patrón coincide con cualquier línea")
	}
	return rule{pattern: re}, nil
}

// Events son los sucesos que una plantilla puede dar.
func Events(tpl *template.Template) []instance.EventKind {
	events := []instance.EventKind{instance.EventReady, instance.EventStopped, instance.EventCrashed, instance.EventLine}
	p := tpl.Patterns()
	if p.Join != nil {
		events = append(events, instance.EventJoin)
	}
	if p.Leave != nil {
		events = append(events, instance.EventLeave)
	}
	return events
}

// facts son los valores que rellenan los huecos de mensajes y comandos.
type facts struct{ instance, schedule, player, line string }

// Valores de ejemplo para validar y para «ejecutar ahora».
var sample = facts{"Instancia", "Tarea", "Jugador", "línea de ejemplo"}

// fill rellena los huecos en una sola pasada: lo que venga del juego no se reinterpreta.
func (f facts) fill(text string) string {
	return strings.NewReplacer("{instance}", f.instance, "{schedule}", f.schedule, "{player}", f.player, "{line}", f.line).Replace(text)
}

// forCommand quita de lo que viene del juego los caracteres que algunas consolas usan para
// encadenar o citar comandos.
func (f facts) forCommand() facts {
	clean := func(s string) string {
		return strings.Map(func(r rune) rune {
			if strings.ContainsRune(";|&\"'`\\$<>{}", r) || unicode.IsControl(r) {
				return -1
			}
			return r
		}, s)
	}
	f.player, f.line = clean(f.player), clean(f.line)
	return f
}

func (st Step) validate(s Schedule, tpl *template.Template, hasWebhook func(string) bool) error {
	if err := st.onlyItsFields(); err != nil {
		return err
	}
	switch st.Action {
	case ActionStart, ActionStop, ActionRestart, ActionBackup:
		return nil
	case ActionWait:
		if st.Seconds < 1 || st.Seconds > maxWait {
			return fault.Invalid("steps.seconds", "debe estar entre 1 y %d", maxWait)
		}
		return nil
	case ActionNotify:
		if !hasWebhook(st.Webhook) {
			return fault.Invalid("steps.webhook", "ese aviso no existe")
		}
		if n := utf8.RuneCountInString(st.Message); n < 1 || n > maxMessage || !utf8.ValidString(st.Message) {
			return fault.Invalid("steps.message", "debe tener entre 1 y %d caracteres", maxMessage)
		}
		return nil
	case ActionSmart:
		return st.checkSmart(tpl)
	case ActionCommand:
		_, err := st.render(tpl, sample)
		if err == nil && s.Trigger.Event != instance.EventJoin && s.Trigger.Event != instance.EventLeave && st.mentions("{player}") {
			return fault.Invalid("steps.args", "{player} solo existe cuando entra o sale un jugador")
		}
		return err
	}
	return fault.Invalid("steps.action", "debe ser start, stop, restart, smart_restart, backup, command, wait o notify")
}

func (st Step) onlyItsFields() error {
	for field, wrong := range map[string]bool{
		"steps.command": st.Command != "" && st.Action != ActionCommand, "steps.args": len(st.Args) > 0 && st.Action != ActionCommand,
		"steps.seconds": st.Seconds != 0 && st.Action != ActionWait, "steps.webhook": st.Webhook != "" && st.Action != ActionNotify,
		"steps.message": st.Message != "" && st.Action != ActionNotify, "steps.restart": st.Restart != nil && st.Action != ActionSmart,
	} {
		if wrong {
			return fault.Invalid(field, "la acción «%s» no usa ese campo", st.Action)
		}
	}
	return nil
}

// smart son las opciones de un smart_restart.
func (st Step) smart() restart.Options {
	if st.Restart == nil {
		return restart.Options{}
	}
	return *st.Restart
}

func (st Step) checkSmart(tpl *template.Template) error {
	if !restart.Supported(tpl) {
		return fault.Invalid("steps.action", "esta plantilla no sabe avisar en el chat; usa restart")
	}
	o, err := st.smart().Clean()
	if e, ok := fault.As(err); ok {
		return fault.Invalid("steps.restart."+e.Field, "%s", e.Message)
	}
	if o.Action == restart.ActionUpdate {
		return fault.Invalid("steps.restart.action", "una tarea programada no actualiza: usa restart o stop")
	}
	return err
}

func (st Step) mentions(hole string) bool {
	for _, v := range st.Args {
		if text, ok := v.(string); ok && strings.Contains(text, hole) {
			return true
		}
	}
	return false
}

// render compone el comando. Los valores se validan después de rellenar los huecos, así que
// un nombre de jugador raro no puede saltarse las reglas del parámetro.
func (st Step) render(tpl *template.Template, f facts) (string, error) {
	command, ok := tpl.Command(st.Command)
	if !ok {
		return "", fault.Invalid("steps.command", "la plantilla no permite ese comando en tareas programadas")
	}
	args := make(map[string]any, len(st.Args))
	for key, value := range st.Args {
		if text, ok := value.(string); ok {
			value = f.forCommand().fill(text)
		}
		args[key] = value
	}
	line, err := command.Render(args)
	var fe *template.FieldError
	if errors.As(err, &fe) {
		return "", fault.Invalid("steps."+fe.Field, "%s", fe.Message)
	}
	return line, err
}

func toJSON(v any) []byte {
	data, err := json.Marshal(v)
	if err != nil {
		panic(err) // solo tipos de este paquete, siempre convertibles
	}
	return data
}
