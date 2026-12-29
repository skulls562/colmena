package auth

import (
	"net/netip"
	"sync"
	"time"
)

const (
	attemptWindow        = 15 * time.Minute
	maxPerAccount        = 5  // por usuario y dirección
	maxPerAddress        = 20 // por dirección, probando varios usuarios
	maxPerAccountGlobal  = 20 // por cuenta, desde cualquier dirección
	maxPerFactor         = 10 // códigos de segundo factor por cuenta, desde cualquier dirección
	maxPerInvite         = 10 // intentos de aceptar una invitación por dirección; no gastan los de entrar
	maxPerInviteCheck    = 20 // consultas públicas de una invitación por dirección; evita sondeos sin límite
	maxPerGoogleStart    = 5  // códigos de Google pedidos por dirección
	maxGoogleStartGlobal = 30 // códigos de Google públicos/no-admin en total, desde cualquier dirección
	maxPerSignup         = 5  // cuentas nuevas pedidas por dirección
	maxSignupGlobal      = 30 // y en total, desde cualquier dirección
	maxTrackedCount      = 10_000
	ipv6Prefix           = 64
)

type attempts struct {
	count int
	since time.Time
}

// limiter cuenta intentos de entrada en ventanas de tiempo fijas, en memoria.
// seen guarda contadores acotados por dirección (puede recortarse bajo avalanchas);
// protected guarda contadores globales de cuentas reales y TOTP, que solo caducan por tiempo.
type limiter struct {
	mu        sync.Mutex
	seen      map[string]attempts
	protected map[string]attempts
}

type limitKey struct {
	key       string
	max       int
	protected bool
}

func loginKeys(ip, username, userID string) []limitKey {
	addr := addressKey(ip)
	keys := []limitKey{
		{key: "u|" + addr + "|" + username, max: maxPerAccount},
		{key: "a|" + addr, max: maxPerAddress},
	}
	if userID != "" {
		keys = append(keys, limitKey{key: "g|" + userID, max: maxPerAccountGlobal, protected: true})
	} else {
		keys = append(keys, limitKey{key: "g|" + username, max: maxPerAccountGlobal})
	}
	return keys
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

// take apunta un intento sin cuenta conocida. Si no quedan, devuelve cuánto hay que esperar.
func (l *limiter) take(ip, username string, now time.Time) time.Duration {
	return l.takeLogin(ip, username, "", now)
}

// takeLogin apunta un intento antes de comprobar la contraseña (así tampoco valen los intentos en
// paralelo). Con userID el tope global vive en protected y no puede expulsarse inundando seen.
func (l *limiter) takeLogin(ip, username, userID string, now time.Time) time.Duration {
	return l.takeKeys(loginKeys(ip, username, userID), now)
}

// takeProtected apunta un intento sobre una clave que no puede ser expulsada por avalanchas de IPs.
func (l *limiter) takeProtected(key string, limit int, now time.Time) time.Duration {
	return l.takeKeys([]limitKey{{key: key, max: limit, protected: true}}, now)
}

func (l *limiter) bucket(protected bool) map[string]attempts {
	if protected {
		return l.protected
	}
	return l.seen
}

func (l *limiter) takeKeys(keys []limitKey, now time.Time) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.sweep(now)
	var wait time.Duration
	for _, k := range keys {
		if a := l.bucket(k.protected)[k.key]; a.count >= k.max {
			wait = max(wait, a.since.Add(attemptWindow).Sub(now))
		}
	}
	if wait > 0 {
		return wait
	}
	for _, k := range keys {
		m := l.bucket(k.protected)
		a, ok := m[k.key]
		if !ok {
			a.since = now
		}
		a.count++
		m[k.key] = a
	}
	return 0
}

// forgetProtected olvida los intentos de una clave protegida tras un acierto.
func (l *limiter) forgetProtected(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.protected, key)
}

// succeedLogin devuelve el intento de una entrada correcta.
func (l *limiter) succeedLogin(ip, username, userID string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	keys := loginKeys(ip, username, userID)
	delete(l.seen, keys[0].key)
	for _, k := range keys[1:] {
		m := l.bucket(k.protected)
		if a, ok := m[k.key]; ok {
			if a.count--; a.count <= 0 {
				delete(m, k.key)
			} else {
				m[k.key] = a
			}
		}
	}
}

func (l *limiter) sweep(now time.Time) {
	if l.seen == nil {
		l.seen = map[string]attempts{}
	}
	if l.protected == nil {
		l.protected = map[string]attempts{}
	}
	for k, a := range l.seen {
		if now.Sub(a.since) >= attemptWindow {
			delete(l.seen, k)
		}
	}
	for k, a := range l.protected {
		if now.Sub(a.since) >= attemptWindow {
			delete(l.protected, k)
		}
	}
	// Bajo un ataque masivo solo se recortan entradas de seen (por IP), nunca las protegidas por cuenta.
	for k := range l.seen {
		if len(l.seen) < maxTrackedCount-2 {
			break
		}
		delete(l.seen, k)
	}
}
