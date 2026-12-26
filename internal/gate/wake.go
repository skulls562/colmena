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
	// byeCannotWake es la misma para todo el que no está en las listas: no dice cuál falta.
	byeCannotWake = "El servidor está dormido y tu nombre no puede despertarlo.\nPide a quien lo administra que lo despierte."

	// wakeEvery y wakeBurst acotan cuántas veces seguidas se puede despertar un servidor.
	wakeEvery = 2 * time.Minute
	wakeBurst = 3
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

func (s *Service) wakeAllowed(instance string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	l := s.wakes[instance]
	if l == nil {
		l = rate.NewLimiter(rate.Every(wakeEvery), wakeBurst)
		s.wakes[instance] = l
	}
	return l.Allow()
}

// wake contesta a un intento de entrada en un servidor apagado. Encenderlo cierra esta puerta y
// corta sus conexiones, así que primero se despide.
func (d *door) wake(conn net.Conn, name, ip string) {
	if !d.mayWake(name, ip) {
		mcwire.Refuse(conn, byeCannotWake)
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
	if !d.waker.Ready() || !d.s.wakeAllowed(d.Instance) {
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
