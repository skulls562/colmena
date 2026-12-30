// Package gate es la portería de los servidores de Minecraft: lo único que un desconocido
// alcanza. Lee el saludo y el nombre de quien llega; si esa pareja de nombre y dirección está
// aprobada, lo une con el servidor real y pasa los bytes tal cual; si no, anota que quiso entrar
// y lo despide. El servidor real escucha solo en este equipo.
//
// También atiende lo que llega por el túnel, que trae la dirección real del jugador. Esa
// dirección solo se cree ahí (Serve): el puerto público nunca interpreta una cabecera PROXY.
package gate

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"strconv"
	"sync"
	"time"

	"golang.org/x/time/rate"

	"github.com/skulls562/colmena/internal/listen"
	"github.com/skulls562/colmena/internal/store"
)

// Límites de una instancia, los del panel del que viene la portería.
const (
	maxTotal    = 100
	reserved    = 30 // cupos que los desconocidos no pueden ocupar
	maxPerIP    = 8
	maxPacket   = 4096
	maxPending  = 30
	maxAsks     = 3 // solicitudes pendientes por dirección
	maxIPs      = 5 // direcciones por nombre
	maxDenied   = 500
	maxSessions = 1000
	maxInvites  = 20

	// asksPerSecond acota las escrituras que provoca una avalancha de desconocidos.
	asksPerSecond = 10
	// askEvery es cada cuánto puede pedir la misma dirección, tras las primeras, y maxAskers, de
	// cuántas se lleva la cuenta.
	askEvery  = 10 * time.Second
	askBurst  = 6
	maxAskers = 10_000

	dbTimeout = 5 * time.Second
)

// Vía por la que llega un jugador.
const (
	Direct = "direct"
	Tunnel = "tunnel"
)

// Options configura la portería.
type Options struct {
	Store *store.Store
	Log   *slog.Logger
	// ListenHost es dónde escuchan los puertos públicos si la instancia no eligió dirección; vacío,
	// en todas las redes.
	ListenHost string

	// Tiempos; cero usa los normales. Solo se cambian en pruebas.
	Timeout    time.Duration // para cada paquete del principio
	MinSession time.Duration // menos es que el servidor lo rechazó: no cuenta como visita
	Sweep      time.Duration // cada cuánto se repasa quién sigue aprobado
}

// Event avisa de que alguien nuevo quiere entrar.
type Event struct {
	Instance string
	// Request es la solicitud y Pending, cuántas hay.
	Request string
	Name    string
	Invited bool
	Pending int
}

// Door es el paso a un servidor encendido.
type Door struct {
	Instance string
	// Gated indica que hay que estar aprobado. Si no, Colmena solo atiende el túnel.
	Gated bool
	// Public es el puerto para los jugadores; con Gated lo abre la portería. Backend es el puerto
	// de este equipo donde escucha el servidor.
	Public, Backend int
	// Host es la dirección de este equipo elegida para los jugadores: la portería escucha en ella
	// o, sin Gated, es donde escucha el juego. Vacía, todas.
	Host string
	// RealIP indica que el juego exige una cabecera PROXY con la dirección real de cada jugador. Solo con Gated:
	// así nadie de la red llega a su puerto a inventarla.
	RealIP bool
	// Dir es la carpeta de la instancia.
	Dir string
}

type wakeKey struct{ instance, ip string }

// Service lleva las porterías de todas las instancias encendidas.
type Service struct {
	opts Options
	// visits son las conexiones en marcha: Shutdown las espera para que anoten su final.
	visits sync.WaitGroup

	mu    sync.Mutex
	doors map[string]*door
	// wakes frena cuántas veces se puede despertar cada servidor, en total y por dirección.
	wakes   map[string]*rate.Limiter
	ipWakes map[wakeKey]*rate.Limiter
	notify  func(Event)
}

// New prepara la portería.
func New(o Options) *Service {
	if o.Timeout == 0 {
		o.Timeout = 8 * time.Second
	}
	if o.MinSession == 0 {
		o.MinSession = 10 * time.Second
	}
	if o.Sweep == 0 {
		o.Sweep = 5 * time.Second
	}
	return &Service{opts: o, doors: map[string]*door{}, wakes: map[string]*rate.Limiter{}, ipWakes: map[wakeKey]*rate.Limiter{}}
}

// Notify registra a quién avisar de las solicitudes nuevas.
func (s *Service) Notify(fn func(Event)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.notify = fn
}

// Open abre el paso a un servidor que se está encendiendo. release lo cierra y corta a quien esté
// dentro; el puerto público queda libre al volver. No espera a nada más, porque quien llama tiene
// la instancia bloqueada.
func (s *Service) Open(d Door) (release func(), err error) { return s.open(d, nil) }

// open abre el paso; con waker, el de un servidor apagado, y el puerto es siempre de la portería.
func (s *Service) open(d Door, waker Waker) (release func(), err error) {
	ctx, cancel := context.WithCancel(context.Background())
	dr := newDoor(ctx, s, d)
	dr.waker = waker
	if d.Gated {
		if err := dr.reload(ctx); err != nil {
			cancel()
			return nil, fmt.Errorf("leer quién puede entrar: %w", err)
		}
	}
	if d.Gated || waker != nil {
		dr.listener, err = net.Listen("tcp", net.JoinHostPort(listen.Host(cmp.Or(d.Host, s.opts.ListenHost)), strconv.Itoa(d.Public)))
		if err != nil {
			cancel()
			return nil, fmt.Errorf("la portería no pudo abrir el puerto %d: %w", d.Public, err)
		}
		go dr.accept()
		if d.Gated {
			go dr.sweep(ctx)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.doors[d.Instance] != nil {
		cancel()
		dr.close()
		return nil, errors.New("la portería de esta instancia ya estaba abierta")
	}
	s.doors[d.Instance] = dr
	return sync.OnceFunc(func() {
		cancel()
		s.mu.Lock()
		delete(s.doors, d.Instance)
		s.mu.Unlock()
		dr.close()
	}), nil
}

func (s *Service) door(instance string) *door {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.doors[instance]
}

// Serve atiende a un jugador que llegó por el túnel desde from. Vuelve cuando se va. Solo la puede
// llamar el cliente del túnel: from decide quién entra.
func (s *Service) Serve(conn net.Conn, instance string, from netip.Addr) {
	defer conn.Close()
	if d := s.door(instance); d != nil {
		d.handle(conn, netip.AddrPortFrom(from, 0), Tunnel) // el puerto del jugador no viaja por el túnel
		return
	}
	s.asleep(conn)
}

// Shutdown espera a que las conexiones que quedaban anoten su final.
func (s *Service) Shutdown(ctx context.Context) {
	done := make(chan struct{})
	go func() { s.visits.Wait(); close(done) }()
	select {
	case <-done:
	case <-ctx.Done():
	}
}
