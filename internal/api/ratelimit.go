package api

import (
	"net/http"
	"strconv"
	"sync"
	"time"
)

const (
	// sourceRequestsPerMinute es cuántas consultas a tiendas externas (Modrinth, CurseForge, Hangar)
	// puede disparar cada usuario por minuto. Protege a Colmena de que le bloqueen la IP.
	sourceRequestsPerMinute = 30
	sourceWindow            = time.Minute
)

// perUserLimit deja pasar hasta max peticiones por usuario en cada ventana deslizante.
type perUserLimit struct {
	max    int
	window time.Duration
	now    func() time.Time

	mu   sync.Mutex
	seen map[string][]time.Time
}

// allow apunta una petición del usuario. Si ya hizo demasiadas, dice cuánto falta para la siguiente.
func (l *perUserLimit) allow(user string) (ok bool, retryAfter time.Duration) {
	now := time.Now
	if l.now != nil {
		now = l.now
	}
	t := now()
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.seen == nil {
		l.seen = map[string][]time.Time{}
	}
	for name, times := range l.seen { // sin esto, los usuarios que se fueron se quedan para siempre
		if len(times) == 0 || t.Sub(times[len(times)-1]) >= l.window {
			delete(l.seen, name)
		}
	}
	recent := l.seen[user]
	for len(recent) > 0 && t.Sub(recent[0]) >= l.window {
		recent = recent[1:]
	}
	if len(recent) >= l.max {
		l.seen[user] = recent
		return false, recent[0].Add(l.window).Sub(t)
	}
	l.seen[user] = append(recent, t)
	return true, 0
}

// limitSources cuenta una consulta a las tiendas externas del usuario de la petición. Pasado el
// máximo da 429 con Retry-After; no se anota en la auditoría para no llenarla con un abuso.
func (s *Server) limitSources(w http.ResponseWriter, r *http.Request) error {
	ok, wait := s.sources.allow(currentUser(r).Username)
	if ok {
		return nil
	}
	secs := int(wait/time.Second) + 1
	sSecs := strconv.Itoa(secs)
	w.Header().Set("Retry-After", sSecs)
	return &apiError{
		Status:        http.StatusTooManyRequests,
		Code:          "too_many_requests",
		Message:       "has hecho demasiadas consultas a las tiendas de plugins y mods; espera " + sSecs + " s y vuelve a probar",
		MessageCode:   "api.sources_rate_limit",
		MessageParams: map[string]string{"seconds": sSecs},
	}
}
