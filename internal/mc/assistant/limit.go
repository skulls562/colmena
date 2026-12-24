package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/skulls562/colmena/internal/fault"
)

const (
	limitWindow = 10 * time.Minute
	// Preguntas por persona y por instancia en cada ventana, y a la vez en todo Colmena.
	maxPerUser     = 15
	maxPerInstance = 25
	maxAtOnce      = 3
)

// ErrLimit indica que hay que esperar. After es cuánto, 0 si no se sabe.
type ErrLimit struct {
	Reason string
	After  time.Duration
}

func (e *ErrLimit) Error() string { return e.Reason }

// reasonOf es lo que se puede contar de un error del asistente o de una tienda.
func reasonOf(err error) string {
	var off *ErrOff
	var limit *ErrLimit
	switch {
	case errors.As(err, &off):
		return off.Reason
	case errors.As(err, &limit):
		return limit.Reason
	}
	return fault.Text(err)
}

// limiter reparte los turnos de preguntar.
type limiter struct {
	now func() time.Time

	mu    sync.Mutex
	seen  map[string][]time.Time
	doing map[string]context.CancelFunc // por instancia, o por persona en la guía
}

func newLimiter(now func() time.Time) *limiter {
	return &limiter{now: now, seen: map[string][]time.Time{}, doing: map[string]context.CancelFunc{}}
}

func (l *limiter) busy(place string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	_, busy := l.doing[place]
	return busy
}

// take pide turno. Si no lo hay, dice cuánto esperar.
func (l *limiter) take(user, place string, cancel context.CancelFunc) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	for k, list := range l.seen {
		if list = slices.DeleteFunc(list, func(t time.Time) bool { return now.Sub(t) >= limitWindow }); len(list) == 0 {
			delete(l.seen, k)
		} else {
			l.seen[k] = list
		}
	}
	if _, busy := l.doing[place]; busy {
		return &ErrLimit{Reason: "El asistente todavía está contestando la pregunta anterior."}
	}
	if len(l.doing) >= maxAtOnce {
		return &ErrLimit{Reason: "El asistente está ocupado con otras preguntas; prueba en un momento."}
	}
	keys := map[string]int{"persona|" + user: maxPerUser, "sitio|" + place: maxPerInstance}
	for k, limit := range keys {
		if list := l.seen[k]; len(list) >= limit {
			after := list[0].Add(limitWindow).Sub(now)
			return &ErrLimit{Reason: fmt.Sprintf("Demasiadas preguntas seguidas; espera %d minutos.", int(after/time.Minute)+1), After: after}
		}
	}
	for k := range keys {
		l.seen[k] = append(l.seen[k], now)
	}
	l.doing[place] = cancel
	return nil
}

func (l *limiter) drop(place string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.doing, place)
}

// Admit pide turno para preguntar sobre un sitio (una instancia). El contexto que devuelve se corta con
// Cancel; hay que llamar a done al terminar.
func (s *Service) Admit(ctx context.Context, user, place string) (_ context.Context, done func(), err error) {
	if _, _, err := s.ready(ctx); err != nil {
		return nil, nil, err // sin asistente no se gasta un turno
	}
	ctx, cancel := context.WithCancel(ctx)
	if err := s.limits.take(user, place, cancel); err != nil {
		cancel()
		return nil, nil, err
	}
	return ctx, func() { cancel(); s.limits.drop(place) }, nil
}

// Cancel corta la pregunta en marcha de una instancia, si la hay.
func (s *Service) Cancel(place string) bool {
	s.limits.mu.Lock()
	defer s.limits.mu.Unlock()
	cancel, ok := s.limits.doing[place]
	if ok {
		cancel()
	}
	return ok
}

// day es lo gastado en un día.
type day struct {
	Day string `json:"day"`
	Usage
}

func (s *Service) today() string { return s.o.Now().Format(time.DateOnly) }

// usedToday son los tokens gastados hoy.
func (s *Service) usedToday(ctx context.Context) (Usage, error) {
	text, err := s.o.Store.Setting(ctx, usageKey)
	if err != nil {
		return Usage{}, err
	}
	var d day
	if text == "" || json.Unmarshal([]byte(text), &d) != nil || d.Day != s.today() {
		return Usage{}, nil
	}
	return d.Usage, nil
}

// lettersPerToken es a ojo: en español y en registros sale entre 3 y 4.
const lettersPerToken = 3

// guess es lo más que puede gastar una pregunta.
func (r Request) guess() Usage {
	letters := len(r.System)
	for _, t := range r.Turns {
		letters += len(t.Content)
	}
	return Usage{letters / lettersPerToken, r.MaxTokens}
}

// reserve aparta los tokens de una pregunta, para que varias a la vez no pasen juntas del tope del día. settle
// los cambia por los que de verdad gastó.
func (s *Service) reserve(ctx context.Context, limit int, guess Usage) (settle func(context.Context, Usage), err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	used, err := s.usedToday(ctx)
	if err != nil {
		return nil, err
	}
	if limit > 0 && used.Input+used.Output+s.reserved >= limit {
		return nil, &ErrLimit{Reason: "Se llegó al límite de tokens de hoy; un administrador puede subirlo en los ajustes del asistente."}
	}
	held := guess.Input + guess.Output
	s.reserved += held
	return func(ctx context.Context, spent Usage) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.reserved -= held
		if spent == (Usage{}) {
			return
		}
		if err := s.spend(ctx, spent); err != nil {
			s.o.Log.Error("anotar los tokens del asistente", "error", err)
		}
	}, nil
}

// spend anota tokens gastados. Llamar con mu.
func (s *Service) spend(ctx context.Context, u Usage) error {
	used, err := s.usedToday(ctx)
	if err != nil {
		return err
	}
	data, err := json.Marshal(day{s.today(), used.plus(u)})
	if err != nil {
		return err
	}
	return s.o.Store.SetSetting(ctx, usageKey, string(data))
}
