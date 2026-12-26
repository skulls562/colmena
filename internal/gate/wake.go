package gate

import (
	"net"
	"time"

	"golang.org/x/time/rate"

	"github.com/skulls562/colmena/internal/gate/mcwire"
)

const (
	labelDormant = "Dormido"
	motdDormant  = "Servidor dormido. Entra para encenderlo."
	byeWaking    = "El servidor estaba dormido: encendiendo, vuelve en un minuto."
	byeBusy      = "El servidor no se puede encender ahora. Prueba en unos minutos."
	// byeDormant es la misma para todo el que intenta despertar sin portería: no distingue si el
	// nombre está en las listas del juego, si está ocupado ni si llegó al límite.
	byeDormant = "El servidor está dormido. Si tu nombre tiene permiso para encenderlo, prueba en un minuto."

	// wakeEvery y wakeBurst acotan cuántas veces seguidas se puede despertar un servidor.
	wakeEvery = 2 * time.Minute
	wakeBurst = 3
	// wakeIPEvery y wakeIPBurst acotan los despertares desde una misma dirección (o red /64 en IPv6).
	wakeIPEvery = 5 * time.Minute
	wakeIPBurst = 2
	maxWakeIPs  = 10_000
)

// Waker es un servidor apagado que se puede encender.
type Waker interface {
	// Listed dice si ese nombre está en las listas del propio juego; solo cuenta sin portería.
	Listed(name string) bool
	// Ready dice si se puede encender ahora: no hay una copia ni una actualización en curso.
	Ready() bool
	Wake()
}

// Sleep atiende el puerto de un servidor apagado: contesta al ping y lo enciende cuando intenta
// entrar alguien que puede. release deja libre el puerto al volver.
func (s *Service) Sleep(d Door, w Waker) (release func(), err error) { return s.open(d, w) }

// mayWake es quién puede despertar un servidor: con la portería, solo quien está aprobado con ese
// nombre desde esa dirección; sin ella, quien está en las listas del juego.
func (d *door) mayWake(name, ip string) bool {
	if d.Gated {
		return d.allows(name, ip)
	}
	return d.waker.Listed(name)
}

func (s *Service) wakeAllowed(instance, ip string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.wakes == nil {
		s.wakes = map[string]*rate.Limiter{}
	}
	if s.ipWakes == nil {
		s.ipWakes = map[wakeKey]*rate.Limiter{}
	}
	instLim := s.wakes[instance]
	if instLim == nil {
		instLim = rate.NewLimiter(rate.Every(wakeEvery), wakeBurst)
		s.wakes[instance] = instLim
	}
	key := wakeKey{instance, ip}
	ipLim := s.ipWakes[key]
	if ipLim == nil {
		if len(s.ipWakes) >= maxWakeIPs {
			s.ipWakes = map[wakeKey]*rate.Limiter{}
		}
		ipLim = rate.NewLimiter(rate.Every(wakeIPEvery), wakeIPBurst)
		s.ipWakes[key] = ipLim
	}
	now := time.Now()
	rInst := instLim.ReserveN(now, 1)
	if !rInst.OK() || rInst.DelayFrom(now) > 0 {
		rInst.CancelAt(now)
		return false
	}
	rIP := ipLim.ReserveN(now, 1)
	if !rIP.OK() || rIP.DelayFrom(now) > 0 {
		rIP.CancelAt(now)
		rInst.CancelAt(now)
		return false
	}
	return true
}

// wake contesta a un intento de entrada en un servidor apagado. Encenderlo cierra esta puerta y
// corta sus conexiones, así que primero se despide.
func (d *door) wake(conn net.Conn, name, ip string) {
	if !d.Gated {
		// Sin portería el nombre llega en claro antes de Mojang: responder siempre lo mismo evita un
		// oráculo de whitelist/ops y limita igual la frecuencia por IP.
		mcwire.Refuse(conn, byeDormant)
		mcwire.Linger(conn)
		if !d.mayWake(name, ip) {
			return
		}
		d.wakeMu.Lock()
		if d.ctx.Err() == nil && d.waker.Ready() && d.s.wakeAllowed(d.Instance, ip) {
			d.waker.Wake()
		}
		d.wakeMu.Unlock()
		return
	}
	if !d.mayWake(name, ip) {
		mcwire.Refuse(conn, byeStranger)
		mcwire.Linger(conn)
		return
	}
	d.wakeMu.Lock()
	if d.ctx.Err() != nil {
		d.wakeMu.Unlock()
		mcwire.Refuse(conn, byeWaking)
		mcwire.Linger(conn)
		return
	}
	if !d.waker.Ready() || !d.s.wakeAllowed(d.Instance, ip) {
		d.wakeMu.Unlock()
		mcwire.Refuse(conn, byeBusy)
		mcwire.Linger(conn)
		return
	}
	mcwire.Refuse(conn, byeWaking)
	mcwire.Linger(conn)
	if d.ctx.Err() == nil {
		d.waker.Wake()
	}
	d.wakeMu.Unlock()
}
