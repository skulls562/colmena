package auth

import (
	"net/netip"
	"sync"
	"time"
)

const (
	attemptWindow   = 15 * time.Minute
	maxPerAccount   = 5  // por usuario y dirección
	maxPerAddress   = 20 // por dirección, probando varios usuarios
	maxPerFactor    = 10 // códigos de segundo factor por cuenta, desde cualquier dirección
	maxTrackedCount = 10_000
	ipv6Prefix      = 64
)

type attempts struct {
	count int
	since time.Time
}

// limiter cuenta intentos de entrada en ventanas de tiempo fijas, en memoria.
type limiter struct {
	mu   sync.Mutex
	seen map[string]attempts
}

type limitKey struct {
	key string
	max int
}

func limitKeys(ip, username string) []limitKey {
	addr := addressKey(ip)
	return []limitKey{{"u|" + addr + "|" + username, maxPerAccount}, {"a|" + addr, maxPerAddress}}
}

// addressKey agrupa IPv6 por /64: un solo equipo suele tener la red entera.
func addressKey(ip string) string {
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return ip
	}
	addr = addr.Unmap()
	if addr.Is6() {
		if p, err := addr.WithZone("").Prefix(ipv6Prefix); err == nil {
			return p.String()
		}
	}
	return addr.String()
}

// take apunta un intento antes de comprobar la contraseña (así tampoco valen los
// intentos en paralelo). Si no quedan, devuelve cuánto hay que esperar.
func (l *limiter) take(ip, username string, now time.Time) time.Duration {
	return l.takeKeys(limitKeys(ip, username), now)
}

func (l *limiter) takeKeys(keys []limitKey, now time.Time) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.sweep(now)
	var wait time.Duration
	for _, k := range keys {
		if a := l.seen[k.key]; a.count >= k.max {
			wait = max(wait, a.since.Add(attemptWindow).Sub(now))
		}
	}
	if wait > 0 {
		return wait
	}
	for _, k := range keys {
		a, ok := l.seen[k.key]
		if !ok {
			a.since = now
		}
		a.count++
		l.seen[k.key] = a
	}
	return 0
}

// forget olvida los intentos de una clave tras un acierto.
func (l *limiter) forget(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.seen, key)
}

// succeed devuelve el intento de una entrada correcta.
func (l *limiter) succeed(ip, username string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	keys := limitKeys(ip, username)
	delete(l.seen, keys[0].key)
	if a, ok := l.seen[keys[1].key]; ok {
		a.count--
		l.seen[keys[1].key] = a
	}
}

func (l *limiter) sweep(now time.Time) {
	if l.seen == nil {
		l.seen = map[string]attempts{}
	}
	for k, a := range l.seen {
		if now.Sub(a.since) >= attemptWindow {
			delete(l.seen, k)
		}
	}
	// Bajo un ataque masivo se olvidan entradas al azar antes que crecer sin fin.
	for k := range l.seen {
		if len(l.seen) < maxTrackedCount {
			break
		}
		delete(l.seen, k)
	}
}
