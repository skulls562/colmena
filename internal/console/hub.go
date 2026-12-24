// Package console interpreta la salida de los juegos, guarda las últimas líneas y
// las reparte en vivo a quienes miran.
package console

import (
	"sync"

	"github.com/skulls562/colmena/internal/task"
)

// Niveles de línea que no vienen del juego.
const (
	LevelDebug   = "debug"
	LevelInfo    = "info"
	LevelWarn    = "warn"
	LevelError   = "error"
	LevelChat    = "chat"
	LevelCommand = "command"
	LevelSystem  = "system"
)

// Tipos de evento.
const (
	EventLine    = "line"
	EventState   = "state"
	EventMetrics = "metrics"
	EventTask    = "task"
	EventAccess  = "access"
	EventRestart = "restart"
)

// Line es una línea de consola. TS va en milisegundos Unix.
type Line struct {
	TS    int64  `json:"ts"`
	Level string `json:"level"`
	Text  string `json:"text"`
	// Whole es false si a la línea le falta su principio (ver ReadLines): no se debe interpretar,
	// porque un jugador podría fabricar así algo que parezca del servidor. No sale por la API.
	Whole bool `json:"-"`
}

// Metrics es el consumo actual de una instancia.
type Metrics struct {
	CPU        float64 `json:"cpu"`
	RAMMB      int     `json:"ram_mb"`
	RAMMaxMB   int     `json:"ram_max_mb"`
	Players    int     `json:"players"`
	PlayersMax int     `json:"players_max"`
}

// Event es lo que recibe quien mira. Su JSON es el contrato del WebSocket: los campos
// de Line y Metrics quedan al mismo nivel que type.
type Event struct {
	Type  string `json:"type"`
	State string `json:"state,omitempty"`
	*Line
	*Metrics
	Task   *task.Task `json:"task,omitempty"`
	Access *Access    `json:"access,omitempty"`
	// Restart es un apagado o reinicio con aviso (restart.Operation).
	Restart any `json:"restart,omitempty"`
}

// Access avisa de que alguien nuevo quiere entrar. No lleva su dirección: la consola la ven todos
// los que tienen cuenta.
type Access struct {
	Request string `json:"request"`
	Name    string `json:"name"`
	Invited bool   `json:"invited"`
	// Pending es cuántas solicitudes esperan respuesta.
	Pending int `json:"pending"`
}

const subscriberBuffer = 1024

// Hub guarda las últimas líneas de una instancia y reparte sus eventos. Publicar nunca
// bloquea: a quien no da abasto se le corta la suscripción.
type Hub struct {
	mu      sync.Mutex
	ring    []Line
	next    int
	full    bool
	state   string
	metrics *Metrics
	subs    map[*Subscription]struct{}
	closed  bool
}

// Subscription es un canal de eventos. C se cierra al cancelar, si el suscriptor va muy
// lento o si se cierra el Hub; Removed distingue este último caso.
type Subscription struct {
	C       <-chan Event
	c       chan Event
	hub     *Hub
	removed bool
}

// NewHub crea un Hub que recuerda las últimas lines líneas.
func NewHub(lines int, state string) *Hub {
	return &Hub{ring: make([]Line, lines), state: state, subs: map[*Subscription]struct{}{}}
}

// PublishLine guarda y reparte una línea.
func (h *Hub) PublishLine(l Line) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.ring[h.next] = l
	h.next = (h.next + 1) % len(h.ring)
	h.full = h.full || h.next == 0
	h.send(Event{Type: EventLine, Line: &l})
}

// PublishState reparte un cambio de estado.
func (h *Hub) PublishState(state string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.state = state
	h.send(Event{Type: EventState, State: state})
}

// PublishMetrics reparte el consumo actual; nil indica que ya no hay proceso.
func (h *Hub) PublishMetrics(m *Metrics) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.metrics = m
	if m != nil {
		h.send(Event{Type: EventMetrics, Metrics: m})
	}
}

// PublishTask reparte el avance de un trabajo largo.
func (h *Hub) PublishTask(t task.Task) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.send(Event{Type: EventTask, Task: &t})
}

// PublishAccess reparte el aviso de que alguien quiere entrar.
func (h *Hub) PublishAccess(a Access) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.send(Event{Type: EventAccess, Access: &a})
}

// PublishRestart reparte el avance de un apagado o reinicio con aviso.
func (h *Hub) PublishRestart(operation any) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.send(Event{Type: EventRestart, Restart: operation})
}

func (h *Hub) send(e Event) {
	for s := range h.subs {
		select {
		case s.c <- e:
		default:
			h.drop(s)
		}
	}
}

func (h *Hub) drop(s *Subscription) {
	if _, ok := h.subs[s]; ok {
		delete(h.subs, s)
		close(s.c)
	}
}

// Subscribe devuelve la situación actual (estado, últimas líneas y consumo) y una
// suscripción a lo que venga después, sin huecos ni repeticiones entre ambas.
func (h *Hub) Subscribe(backlog int) ([]Event, *Subscription) {
	h.mu.Lock()
	defer h.mu.Unlock()
	c := make(chan Event, subscriberBuffer)
	s := &Subscription{C: c, c: c, hub: h}
	if h.closed {
		s.removed = true
		close(c)
		return nil, s
	}
	h.subs[s] = struct{}{}
	events := []Event{{Type: EventState, State: h.state}}
	for _, l := range h.last(backlog) {
		events = append(events, Event{Type: EventLine, Line: &l})
	}
	if h.metrics != nil {
		events = append(events, Event{Type: EventMetrics, Metrics: h.metrics})
	}
	return events, s
}

func (h *Hub) last(n int) []Line {
	var lines []Line
	if h.full {
		lines = append(lines, h.ring[h.next:]...)
	}
	lines = append(lines, h.ring[:h.next]...)
	return lines[max(0, len(lines)-n):]
}

// Close corta todas las suscripciones porque la instancia dejó de existir.
func (h *Hub) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closed = true
	for s := range h.subs {
		s.removed = true
		h.drop(s)
	}
}

// Cancel termina la suscripción. Se puede llamar varias veces.
func (s *Subscription) Cancel() {
	s.hub.mu.Lock()
	defer s.hub.mu.Unlock()
	s.hub.drop(s)
}

// Removed indica si C se cerró porque la instancia se borró.
func (s *Subscription) Removed() bool {
	s.hub.mu.Lock()
	defer s.hub.mu.Unlock()
	return s.removed
}
