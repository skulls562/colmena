package hub

import (
	"maps"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"

	"golang.org/x/time/rate"
)

// maxKeys acota la memoria de un quota. Lleno de claves activas, no admite nuevas.
const maxKeys = 10_000

// quota lleva un ritmo por clave.
type quota struct {
	every rate.Limit
	burst int

	mu   sync.Mutex
	list map[string]*rate.Limiter
}

func newQuota(every rate.Limit, burst int) *quota {
	return &quota{every: every, burst: burst, list: map[string]*rate.Limiter{}}
}

func (q *quota) allow(key string) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	l := q.list[key]
	if l == nil {
		if len(q.list) >= maxKeys {
			// Quien ya recuperó todo su ritmo no necesita recordarse.
			maps.DeleteFunc(q.list, func(_ string, l *rate.Limiter) bool { return l.Tokens() >= float64(q.burst) })
		}
		if len(q.list) >= maxKeys {
			return false
		}
		l = rate.NewLimiter(q.every, q.burst)
		q.list[key] = l
	}
	return l.Allow()
}

// caller es de dónde viene una petición. Siempre llega por el programa que publica la central, en este equipo, así que
// se usa el último valor que él puso. No se guarda ni se registra. En IPv6 cuenta la red, que es de una sola persona.
func caller(r *http.Request) string {
	list := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	ip, err := netip.ParseAddr(strings.TrimSpace(list[len(list)-1]))
	if err != nil {
		return ""
	}
	ip = ip.Unmap()
	if ip.Is6() {
		if net, err := ip.WithZone("").Prefix(64); err == nil {
			return net.String()
		}
	}
	return ip.String()
}

// capped limita las conexiones abiertas a la vez, también las que aún no han dicho nada.
type capped struct {
	net.Listener
	slots chan struct{}
}

func (c capped) Accept() (net.Conn, error) {
	c.slots <- struct{}{}
	conn, err := c.Listener.Accept()
	if err != nil {
		<-c.slots
		return nil, err
	}
	return &cappedConn{Conn: conn, release: sync.OnceFunc(func() { <-c.slots })}, nil
}

type cappedConn struct {
	net.Conn
	release func()
}

func (c *cappedConn) Close() error {
	defer c.release()
	return c.Conn.Close()
}
