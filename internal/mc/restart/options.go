// Package restart apaga o reinicia un servidor con consideración hacia quien está jugando: avisa en el
// chat con una cuenta atrás o espera a que no quede nadie, y se puede cancelar hasta el último momento.
package restart

import (
	"fmt"
	"slices"

	"github.com/skulls562/colmena/internal/fault"
)

// Lo que se hace al final.
const (
	ActionRestart = "restart"
	ActionStop    = "stop"
	// ActionUpdate apaga, actualiza y vuelve a encender.
	ActionUpdate = "update"
)

// Cuándo se hace.
const (
	// ModeCountdown avisa y lo hace al terminar la cuenta.
	ModeCountdown = "countdown"
	// ModeWhenEmpty espera a que no quede nadie, sin molestar.
	ModeWhenEmpty = "when_empty"
)

// Qué pasa si no se vacía a tiempo.
const (
	// TimeoutForce empieza entonces la cuenta atrás.
	TimeoutForce = "force"
	// TimeoutCancel lo deja para otro día.
	TimeoutCancel = "cancel"
)

const (
	minSeconds, defSeconds, maxSeconds = 5, 60, 3600
	minWait, defWait, maxWait          = 60, 3600, 24 * 3600
)

// Options es cómo se quiere hacer. Lo que falta toma su valor normal en Clean.
type Options struct {
	Action string `json:"action,omitempty"`
	Mode   string `json:"mode,omitempty"`
	// Seconds es lo que dura la cuenta atrás.
	Seconds int `json:"seconds,omitempty"`
	// MaxWaitS es lo que se espera a que se vacíe y OnTimeout, qué hacer después. Solo con ModeWhenEmpty.
	MaxWaitS  int    `json:"max_wait_s,omitempty"`
	OnTimeout string `json:"on_timeout,omitempty"`
	// AlwaysCount hace la cuenta atrás entera aunque no haya nadie.
	AlwaysCount bool `json:"always_count,omitempty"`
}

// Clean completa y valida las opciones.
func (o Options) Clean() (Options, error) {
	choose := func(field string, value *string, options ...string) error {
		if *value == "" {
			*value = options[0]
		}
		if !slices.Contains(options, *value) {
			return fault.Invalid(field, "debe ser uno de: %v", options)
		}
		return nil
	}
	between := func(field string, value *int, low, normal, high int) error {
		if *value == 0 {
			*value = normal
		}
		if *value < low || *value > high {
			return fault.Invalid(field, "debe estar entre %d y %d segundos", low, high)
		}
		return nil
	}
	if err := choose("action", &o.Action, ActionRestart, ActionStop, ActionUpdate); err != nil {
		return o, err
	}
	if err := choose("mode", &o.Mode, ModeCountdown, ModeWhenEmpty); err != nil {
		return o, err
	}
	if err := between("seconds", &o.Seconds, minSeconds, defSeconds, maxSeconds); err != nil {
		return o, err
	}
	if o.Mode == ModeCountdown {
		if o.MaxWaitS != 0 || o.OnTimeout != "" {
			return o, fault.Invalid("mode", "max_wait_s y on_timeout solo se usan con when_empty")
		}
		return o, nil
	}
	if o.AlwaysCount {
		return o, fault.Invalid("always_count", "solo se usa con countdown")
	}
	if err := between("max_wait_s", &o.MaxWaitS, minWait, defWait, maxWait); err != nil {
		return o, err
	}
	return o, choose("on_timeout", &o.OnTimeout, TimeoutForce, TimeoutCancel)
}

// verbs es cómo se anuncia cada acción. Sin tildes: algunos servidores antiguos las estropean en Windows.
var verbs = map[string]string{ActionRestart: "se reinicia", ActionStop: "se apaga", ActionUpdate: "se actualiza"}

// Los textos del chat son fijos: solo cambia el tiempo que falta.
func warning(action string, seconds int) string {
	return "El servidor " + verbs[action] + " en " + remaining(seconds)
}

func calledOff(action string) string {
	return "Falsa alarma: el servidor ya no " + verbs[action]
}

// remaining dice un tiempo en palabras.
func remaining(seconds int) string {
	unit := func(n int, one, many string) string {
		if n == 1 {
			return "1 " + one
		}
		return fmt.Sprintf("%d %s", n, many)
	}
	minutes, rest := seconds/60, seconds%60
	switch {
	case minutes == 0:
		return unit(rest, "segundo", "segundos")
	case rest == 0:
		return unit(minutes, "minuto", "minutos")
	}
	return unit(minutes, "minuto", "minutos") + " y " + unit(rest, "segundo", "segundos")
}

// marks son los momentos en que se avisa, en segundos antes del final; además, al empezar.
var marks = []int{1800, 900, 600, 300, 120, 60, 30, 10, 5, 4, 3, 2, 1}
