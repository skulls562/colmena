package modrinth

import (
	"context"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/skulls562/colmena/internal/fault"
)

const (
	// Modrinth admite 300 peticiones por minuto y dirección; se deja margen para otros programas
	// de este equipo.
	perMinute = 240
	window    = time.Minute
	// maxWait es lo más que se espera un turno antes de decirlo.
	maxWait = 15 * time.Second
	// reserve es cuántas peticiones se dejan sin usar de las que Modrinth dice que quedan.
	reserve = 5
)

// limiter reparte las peticiones según lo que dicen las cabeceras X-Ratelimit y, por si no
// vinieran, con una cuenta propia.
type limiter struct {
	next  http.RoundTripper
	now   func() time.Time
	sleep func(context.Context, time.Duration) error

	mu     sync.Mutex
	recent []time.Time // peticiones del último minuto
	until  time.Time   // hasta cuándo no pedir nada
}

func (l *limiter) RoundTrip(r *http.Request) (*http.Response, error) {
	for {
		wait := l.take()
		if wait == 0 {
			break
		}
		if wait > maxWait {
			return nil, fault.Unavailable("se hicieron demasiadas consultas a Modrinth; espera %d segundos", int(wait/time.Second)+1)
		}
		if err := l.sleep(r.Context(), wait); err != nil {
			return nil, err
		}
	}
	resp, err := l.next.RoundTrip(r)
	if resp != nil {
		l.learn(resp.Header)
	}
	return resp, err
}

// take apunta una petición o devuelve cuánto falta para poder hacerla.
func (l *limiter) take() time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if now.Before(l.until) {
		return l.until.Sub(now)
	}
	for len(l.recent) > 0 && now.Sub(l.recent[0]) >= window {
		l.recent = l.recent[1:]
	}
	if len(l.recent) >= perMinute {
		return window - now.Sub(l.recent[0])
	}
	l.recent = append(l.recent, now)
	return 0
}

func (l *limiter) learn(h http.Header) {
	left, err := strconv.Atoi(h.Get("X-Ratelimit-Remaining"))
	reset, err2 := strconv.Atoi(h.Get("X-Ratelimit-Reset"))
	if err != nil || err2 != nil || left > reserve || reset <= 0 {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.until = l.now().Add(min(time.Duration(reset)*time.Second, window))
}

func pause(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// Limit devuelve un cliente igual que c que respeta los límites de Modrinth.
func Limit(c *http.Client) *http.Client {
	next := c.Transport
	if next == nil {
		next = http.DefaultTransport
	}
	limited := *c
	limited.Transport = &limiter{next: next, now: time.Now, sleep: pause}
	return &limited
}
