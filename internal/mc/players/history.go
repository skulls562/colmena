package players

import (
	"context"
	"encoding/json"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/skulls562/colmena/internal/console"
)

const (
	maxVisitors = 100
	maxSessions = 10
	saveTimeout = 5 * time.Second
)

// Session es una visita de un jugador. Left queda vacío mientras sigue dentro; EndedBy dice cómo
// terminó cuando no fue porque saliera: «server_stopped» si se cerró el servidor.
type Session struct {
	Joined  time.Time  `json:"joined"`
	Left    *time.Time `json:"left,omitempty"`
	EndedBy string     `json:"ended_by,omitempty"`
}

// Visitor es un jugador y sus últimas visitas, la más reciente al final.
type Visitor struct {
	Name     string    `json:"name"`
	Sessions []Session `json:"sessions"`
}

// Online es un jugador conectado ahora y desde cuándo, según la consola.
type Online struct {
	Name  string    `json:"name"`
	Since time.Time `json:"since"`
}

// Tracker lleva el historial de entradas y salidas de cada instancia, a partir de lo que dice su
// consola. No inventa horas: cada una es la de la línea que la anunció o la del aviso de que el
// servidor se cerró.
type Tracker struct {
	settings Settings
	log      *slog.Logger

	mu    sync.Mutex
	rooms map[string]*room
	pings map[string]cachedStatus
}

type room struct {
	visitors []Visitor // por orden de última visita
	loaded   bool
}

// NewTracker crea el historial. settings guarda lo que se va sabiendo; puede ser nil.
func NewTracker(settings Settings, log *slog.Logger) *Tracker {
	if log == nil {
		log = slog.Default()
	}
	return &Tracker{settings: settings, log: log, rooms: map[string]*room{}, pings: map[string]cachedStatus{}}
}

func historyKey(instance string) string { return "mc.history." + instance }

// room devuelve el historial de una instancia, leyéndolo la primera vez. Llamar con mu.
func (t *Tracker) room(id string) *room {
	r := t.rooms[id]
	if r == nil {
		r = &room{}
		t.rooms[id] = r
	}
	if !r.loaded {
		r.loaded = true
		if t.settings != nil {
			ctx, cancel := context.WithTimeout(context.Background(), saveTimeout)
			text, err := t.settings.Setting(ctx, historyKey(id))
			cancel()
			if err != nil {
				t.log.Warn("leer el historial de jugadores", "instance", id, "error", err)
			} else if text != "" {
				_ = json.Unmarshal([]byte(text), &r.visitors) // dañado: se empieza de cero
				r.visitors = clean(r.visitors)
			}
		}
	}
	return r
}

// clean quita nombres no válidos y recorta lo de más: el valor guardado no es de fiar.
func clean(in []Visitor) []Visitor {
	out := []Visitor{}
	for _, v := range in {
		if !ValidName(v.Name) || len(v.Sessions) == 0 {
			continue
		}
		v.Sessions = v.Sessions[max(0, len(v.Sessions)-maxSessions):]
		out = append(out, v)
	}
	return out[max(0, len(out)-maxVisitors):]
}

// Observe anota lo que dice una línea de la consola ya interpretada.
func (t *Tracker) Observe(instance string, at time.Time, f console.Facts) {
	if (f.Join == "" || !ValidName(f.Join)) && (f.Leave == "" || !ValidName(f.Leave)) {
		return
	}
	t.mu.Lock()
	r := t.room(instance)
	if f.Join != "" && ValidName(f.Join) {
		r.join(f.Join, at)
	}
	if f.Leave != "" && ValidName(f.Leave) {
		r.close(f.Leave, at, "")
	}
	data := snapshot(r)
	t.mu.Unlock()
	t.save(instance, data)
}

// Closed anota que el servidor se cerró: quien estaba dentro ya no está.
func (t *Tracker) Closed(instance string, at time.Time) {
	t.mu.Lock()
	r := t.room(instance)
	changed := false
	for i := range r.visitors {
		if s := &r.visitors[i].Sessions[len(r.visitors[i].Sessions)-1]; s.Left == nil {
			left := at
			s.Left, s.EndedBy, changed = &left, "server_stopped", true
		}
	}
	data := snapshot(r)
	t.mu.Unlock()
	if changed {
		t.save(instance, data)
	}
}

func (r *room) join(name string, at time.Time) {
	i := slices.IndexFunc(r.visitors, func(v Visitor) bool { return v.Name == name })
	v := Visitor{Name: name}
	if i >= 0 {
		v = r.visitors[i]
		if v.Sessions[len(v.Sessions)-1].Left == nil {
			return // ya estaba dentro: una línea repetida (volver a leer lo mismo) no abre otra visita
		}
		r.visitors = slices.Delete(r.visitors, i, i+1)
	}
	v.Sessions = append(slices.Clone(v.Sessions), Session{Joined: at})
	v.Sessions = v.Sessions[max(0, len(v.Sessions)-maxSessions):]
	r.visitors = append(r.visitors, v)
	if len(r.visitors) > maxVisitors {
		r.visitors = r.visitors[len(r.visitors)-maxVisitors:]
	}
}

func (r *room) close(name string, at time.Time, by string) {
	i := slices.IndexFunc(r.visitors, func(v Visitor) bool { return v.Name == name })
	if i < 0 {
		return
	}
	s := &r.visitors[i].Sessions[len(r.visitors[i].Sessions)-1]
	if s.Left == nil {
		left := at
		s.Left, s.EndedBy = &left, by
	}
}

func snapshot(r *room) []Visitor {
	out := make([]Visitor, len(r.visitors))
	for i, v := range r.visitors {
		out[i] = Visitor{Name: v.Name, Sessions: slices.Clone(v.Sessions)}
	}
	return out
}

func (t *Tracker) save(instance string, data []Visitor) {
	if t.settings == nil {
		return
	}
	text, err := json.Marshal(data)
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), saveTimeout)
	defer cancel()
	if err := t.settings.SetSetting(ctx, historyKey(instance), string(text)); err != nil {
		t.log.Warn("guardar el historial de jugadores", "instance", instance, "error", err)
	}
}

// History devuelve los jugadores que han pasado, el más reciente primero.
func (t *Tracker) History(instance string) []Visitor {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := snapshot(t.room(instance))
	slices.Reverse(out)
	return out
}

// Online devuelve quién está dentro según el historial: los de la última visita sin cerrar.
func (t *Tracker) Online(instance string) []Online {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := []Online{}
	for _, v := range t.room(instance).visitors {
		if s := v.Sessions[len(v.Sessions)-1]; s.Left == nil {
			out = append(out, Online{v.Name, s.Joined})
		}
	}
	slices.SortFunc(out, func(a, b Online) int { return a.Since.Compare(b.Since) })
	return out
}

// statusTTL es cuánto vale una respuesta del propio servidor: así mirar la pantalla de jugadores muchas veces no
// llena de preguntas al juego.
const statusTTL = 3 * time.Second

type cachedStatus struct {
	at     time.Time
	status Status
	err    error
}

// Status le pregunta a la instancia por su estado (el ping de la lista de servidores), con una copia
// de unos segundos. proxied es el de Ping.
func (t *Tracker) Status(ctx context.Context, instance string, port int, proxied bool) (Status, error) {
	t.mu.Lock()
	if c, ok := t.pings[instance]; ok && time.Since(c.at) < statusTTL {
		t.mu.Unlock()
		return c.status, c.err
	}
	t.mu.Unlock()
	st, err := Ping(ctx, "127.0.0.1", port, proxied)
	t.mu.Lock()
	t.pings[instance] = cachedStatus{time.Now(), st, err}
	t.mu.Unlock()
	return st, err
}
