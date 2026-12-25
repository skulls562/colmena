package relay

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/hashicorp/yamux"
	"golang.org/x/time/rate"

	"github.com/skulls562/colmena/internal/tunnel/link"
)

const (
	chunk = 16 << 10
	// burst deja salir de golpe un trozo de mundo al entrar.
	burst = 256 << 10
)

// session es una Colmena conectada.
type session struct {
	mux       *yamux.Session
	control   *yamux.Stream
	bandwidth *rate.Limiter
	sending   sync.Mutex // protege control al escribir

	mu      sync.Mutex
	account Account // ID no cambia y se lee sin mu; lo demás, con current
	callers *tally
}

// newSession empieza una sesión con reserved cupos para direcciones conocidas.
func newSession(a Account, mux *yamux.Session, reserved int) *session {
	return &session{
		mux: mux, account: a, callers: newTally(a.Limits.Conns, reserved, a.Limits.PerIP, 0),
		bandwidth: rate.NewLimiter(rate.Limit(a.Limits.KBps<<10), burst),
	}
}

// openControl espera el canal de control, que abre Colmena.
func (x *session) openControl() error {
	ctx, cancel := context.WithTimeout(context.Background(), greetTimeout)
	defer cancel()
	control, err := x.mux.AcceptStreamWithContext(ctx)
	if err != nil {
		return err
	}
	x.sending.Lock()
	defer x.sending.Unlock()
	x.control = control
	return nil
}

func (x *session) current() Account {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.account
}

// update cambia los límites sin cortar a nadie.
func (x *session) update(a Account, reserved int) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.account.Limits == a.Limits {
		return
	}
	x.account.Limits = a.Limits
	x.callers.resize(a.Limits.Conns, reserved, a.Limits.PerIP)
	x.bandwidth.SetLimit(rate.Limit(a.Limits.KBps << 10))
}

func (x *session) send(r link.Reply) error {
	x.sending.Lock()
	defer x.sending.Unlock()
	if x.control == nil {
		return errors.New("la sesión aún no tiene canal de control")
	}
	if err := x.control.SetWriteDeadline(time.Now().Add(greetTimeout)); err != nil {
		return err
	}
	return link.Write(x.control, r)
}

// bye dice por qué se cierra y cierra.
func (x *session) bye(reason string) {
	if x.send(link.Reply{Bye: reason}) == nil {
		_ = x.control.Close()
		select { // da tiempo a que Colmena lo lea y cierre ella
		case <-x.mux.CloseChan():
		case <-time.After(2 * time.Second):
		}
	}
	x.mux.Close()
}

// refuseStrays cierra los canales que Colmena abra sin que se los pidan; muchos, y se corta.
func (x *session) refuseStrays() {
	for range maxStrays {
		stream, err := x.mux.AcceptStream()
		if err != nil {
			return
		}
		stream.Close()
	}
	x.mux.Close()
}

// tally cuenta conexiones a la vez, en total y por dirección, y las nuevas por minuto.
type tally struct {
	mu        sync.Mutex
	total     int
	perIP     map[string]int
	max       int
	reserved  int // de max, los que solo ocupan direcciones conocidas
	maxPerIP  int
	perMinute int // 0, sin límite
	window    time.Time
	recent    map[string]int
}

// maxRecent acota la memoria de las direcciones vistas en el último minuto.
const maxRecent = 100_000

func newTally(limit, reserved, perIP, perMinute int) *tally {
	return &tally{max: limit, reserved: reserved, maxPerIP: perIP, perMinute: perMinute, perIP: map[string]int{}, recent: map[string]int{}}
}

func (t *tally) resize(limit, reserved, perIP int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.max, t.reserved, t.maxPerIP = limit, reserved, perIP
}

// enter cuenta una conexión y dice si cabe sin tocar los cupos reservados.
func (t *tally) enter(ip string, now time.Time) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.perMinute > 0 {
		if now.Sub(t.window) >= time.Minute || len(t.recent) >= maxRecent {
			t.window, t.recent = now, map[string]int{}
		}
		if t.recent[ip]++; t.recent[ip] > t.perMinute {
			return false
		}
	}
	return t.add(ip, t.max-t.reserved)
}

// enterKnown es el segundo intento de una conexión que no cupo en enter y es de una dirección
// conocida. Los topes por dirección y por minuto son los mismos.
func (t *tally) enterKnown(ip string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.perMinute > 0 && t.recent[ip] > t.perMinute {
		return false
	}
	return t.add(ip, t.max)
}

func (t *tally) add(ip string, limit int) bool {
	if t.total >= limit || t.perIP[ip] >= t.maxPerIP {
		return false
	}
	t.total++
	t.perIP[ip]++
	return true
}

func (t *tally) leave(ip string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.total--
	if t.perIP[ip]--; t.perIP[ip] == 0 {
		delete(t.perIP, ip)
	}
}
