package gate

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/time/rate"

	"github.com/skulls562/colmena/internal/gate/mcwire"
	"github.com/skulls562/colmena/internal/store"
)

const (
	labelPrivate = "Privado"
	motdPrivate  = "Servidor privado. Entra para pedir acceso."
	labelWait    = "Un momento"
	motdWait     = "El servidor está arrancando. Prueba en un minuto."
	motdAsleep   = "El servidor está apagado."

	// byeStranger es la misma para todos: no dice si el nombre existe, si está aprobado desde otra
	// dirección ni si se rechazó.
	byeStranger = "Servidor privado: se envió tu solicitud.\nCuando te acepten, vuelve a entrar."

	acceptPause = 100 * time.Millisecond
)

// door es el paso a una instancia encendida.
type door struct {
	Door
	s        *Service
	ctx      context.Context
	listener net.Listener
	waker    Waker      // solo si el servidor está apagado y se enciende al intentar entrar
	wakeMu   sync.Mutex // serializa el despertar para no quemar el cupo en paralelo
	lists    atomic.Pointer[lists]
	// loading hace que una lectura vieja de las listas no se publique después de una nueva.
	loading sync.Mutex
	asks    askLimits

	mu      sync.Mutex
	closed  bool
	total   int
	perIP   map[string]int
	conns   map[net.Conn]struct{}
	players map[*player]struct{}
}

// player es alguien que está pasando hacia el servidor.
type player struct {
	name, ip, via string
	since         time.Time
	conn          net.Conn
}

// lists es quién puede entrar, en memoria para decidir sin tocar el disco.
type lists struct {
	allowed map[pair]bool
	denied  map[pair]bool
	// known son las direcciones con algún aprobado: ven el servidor real en su lista.
	known map[string]bool
}

type pair struct{ name, ip string }

func newDoor(ctx context.Context, s *Service, d Door) *door {
	dr := &door{
		Door: d, s: s, ctx: ctx,
		perIP: map[string]int{}, conns: map[net.Conn]struct{}{}, players: map[*player]struct{}{},
	}
	dr.asks.reset()
	dr.lists.Store(&lists{})
	return dr
}

// reload vuelve a leer quién puede entrar y echa a quien ya no.
func (d *door) reload(ctx context.Context) error {
	d.loading.Lock()
	defer d.loading.Unlock()
	ctx, cancel := context.WithTimeout(ctx, dbTimeout)
	defer cancel()
	allowed, err := d.s.opts.Store.AllowedAccess(ctx, d.Instance)
	if err != nil {
		return err
	}
	denied, err := d.s.opts.Store.DeniedAccess(ctx, d.Instance)
	if err != nil {
		return err
	}
	next := &lists{allowed: map[pair]bool{}, denied: map[pair]bool{}, known: map[string]bool{}}
	for _, e := range allowed {
		next.allowed[pair{e.Name, e.IP}], next.known[e.IP] = true, true
	}
	for _, e := range denied {
		next.denied[pair{e.Name, e.IP}] = true
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.lists.Store(next)
	for p := range d.players {
		if !d.allows(p.name, p.ip) {
			go p.conn.Close() // cerrar un canal del túnel puede tardar si el relay no lee
		}
	}
	return nil
}

func (d *door) allows(name, ip string) bool {
	return !d.Gated || d.lists.Load().allowed[pair{name, ip}]
}

// sweep repasa la lista cada poco: los cambios ya la actualizan al momento, y esto cubre lo que se
// cambie en la base sin pasar por aquí.
func (d *door) sweep(ctx context.Context) {
	tick := time.NewTicker(d.s.opts.Sweep)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		if err := d.reload(ctx); err != nil && ctx.Err() == nil {
			d.s.opts.Log.Error("repasar quién puede entrar", "instance", d.Instance, "error", err)
		}
	}
}

func (d *door) accept() {
	for {
		conn, err := d.listener.Accept()
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil { // p. ej. sin descriptores libres: pasa solo
			d.s.opts.Log.Warn("la portería no pudo aceptar una conexión", "instance", d.Instance, "error", err)
			time.Sleep(acceptPause)
			continue
		}
		from, ok := conn.RemoteAddr().(*net.TCPAddr)
		if !ok {
			conn.Close()
			continue
		}
		go func() {
			defer conn.Close()
			d.handle(conn, from.AddrPort(), Direct)
		}()
	}
}

func (d *door) close() {
	if d.listener != nil {
		d.listener.Close()
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.closed = true
	for c := range d.conns {
		go c.Close() // cerrar un canal del túnel puede tardar si el relay no lee
	}
}

// enter cuenta una conexión y dice si cabe.
func (d *door) enter(conn net.Conn, ip string) bool {
	limit := maxTotal
	if d.Gated && !d.lists.Load().known[ip] {
		limit -= reserved
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed || d.total >= limit || d.perIP[ip] >= maxPerIP {
		return false
	}
	d.total++
	d.perIP[ip]++
	d.conns[conn] = struct{}{}
	d.s.visits.Add(1)
	return true
}

func (d *door) leave(conn net.Conn, ip string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.total--
	if d.perIP[ip]--; d.perIP[ip] == 0 {
		delete(d.perIP, ip)
	}
	delete(d.conns, conn)
	d.s.visits.Done()
}

// handle atiende una conexión de principio a fin. No la cierra.
func (d *door) handle(conn net.Conn, from netip.AddrPort, via string) {
	ip := mcwire.Address(from.Addr())
	if !d.enter(conn, ip) {
		return
	}
	defer d.leave(conn, ip)
	hello, err := d.s.hello(conn)
	if err != nil {
		return // tráfico basura o conexión caída: se cierra sin contestar
	}
	if hello.Next == mcwire.Status {
		d.status(conn, from, ip, hello)
		return
	}
	d.login(conn, from, ip, via, hello)
}

func (s *Service) hello(conn net.Conn) (mcwire.Handshake, error) {
	body, err := mcwire.Next(conn, maxPacket, s.opts.Timeout)
	if err != nil {
		return mcwire.Handshake{}, err
	}
	return mcwire.ParseHandshake(body)
}

func (d *door) status(conn net.Conn, from netip.AddrPort, ip string, hello mcwire.Handshake) {
	if d.Gated && !d.lists.Load().known[ip] {
		mcwire.AnswerStatus(conn, d.s.opts.Timeout, labelPrivate, motdPrivate)
		return
	}
	if d.waker != nil {
		mcwire.AnswerStatus(conn, d.s.opts.Timeout, labelDormant, motdDormant)
		return
	}
	back, err := d.dial()
	if err != nil {
		mcwire.AnswerStatus(conn, d.s.opts.Timeout, labelWait, motdWait)
		return
	}
	defer back.Close()
	d.pipe(conn, back, from, hello.Encode())
}

func (d *door) login(conn net.Conn, from netip.AddrPort, ip, via string, hello mcwire.Handshake) {
	body, err := mcwire.Next(conn, maxPacket, d.s.opts.Timeout)
	if err != nil {
		return
	}
	name, login, err := mcwire.ParseLogin(body)
	if err != nil {
		return
	}
	if d.waker != nil && !d.Gated {
		d.wake(conn, name, ip)
		return
	}
	if !d.allows(name, ip) {
		// Primero la respuesta, igual para todos; lo que se anota después no se nota desde fuera.
		mcwire.Refuse(conn, byeStranger)
		d.ask(name, ip, via, hello.Host)
		mcwire.Linger(conn)
		return
	}
	if d.waker != nil {
		d.wake(conn, name, ip)
		return
	}
	p := &player{name: name, ip: ip, via: via, since: time.Now(), conn: conn}
	d.mu.Lock()
	d.players[p] = struct{}{}
	still := d.allows(name, ip) // pudo dejar de estarlo mientras tanto
	d.mu.Unlock()
	defer func() {
		d.mu.Lock()
		delete(d.players, p)
		d.mu.Unlock()
	}()
	if !still {
		return
	}
	back, err := d.dial()
	if err != nil {
		mcwire.Refuse(conn, motdWait)
		mcwire.Linger(conn)
		return
	}
	defer back.Close()
	defer d.visit(p)()
	d.pipe(conn, back, from, append(hello.Encode(), login...))
}

func (d *door) dial() (net.Conn, error) {
	host := "127.0.0.1"
	if a, err := netip.ParseAddr(d.Host); err == nil && !d.Gated && !a.IsUnspecified() {
		host = d.Host
	}
	dialer := net.Dialer{Timeout: d.s.opts.Timeout}
	return dialer.DialContext(d.ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(d.Backend)))
}

// visit anota la visita cuando ya dura lo suficiente. La función que devuelve anota el final.
func (d *door) visit(p *player) (end func()) {
	recorded := make(chan int64, 1)
	timer := time.AfterFunc(d.s.opts.MinSession, func() {
		var id int64
		defer func() { recorded <- id }()
		ctx, cancel := context.WithTimeout(context.Background(), dbTimeout)
		defer cancel()
		var err error
		// El historial nunca debe cortar a un jugador: si falla, solo se avisa.
		id, err = d.s.opts.Store.StartAccessSession(ctx, d.Instance, store.AccessSession{Name: p.name, IP: p.ip, Via: p.via, StartedAt: p.since}, maxSessions)
		if err != nil {
			d.s.opts.Log.Error("guardar una visita", "instance", d.Instance, "error", err)
		}
	})
	return func() {
		if timer.Stop() {
			return
		}
		id := <-recorded
		if id == 0 {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), dbTimeout)
		defer cancel()
		if err := d.s.opts.Store.EndAccessSession(ctx, id, time.Now()); err != nil {
			d.s.opts.Log.Error("guardar el final de una visita", "instance", d.Instance, "error", err)
		}
	}
}

// askLimits acota las solicitudes que se guardan. Cada dirección tiene su propio ritmo, para que
// quien inunda gaste el suyo y no el de los demás, y las que traen un código van por otro carril.
type askLimits struct {
	all, invited *rate.Limiter
	mu           sync.Mutex
	perIP        map[string]*rate.Limiter
}

func (a *askLimits) reset() {
	a.all, a.invited, a.perIP = rate.NewLimiter(asksPerSecond, maxPending), rate.NewLimiter(asksPerSecond, maxPending), map[string]*rate.Limiter{}
}

func (a *askLimits) allow(ip string, invited bool) bool {
	a.mu.Lock()
	own := a.perIP[ip]
	if own == nil {
		if len(a.perIP) >= maxAskers {
			a.perIP = map[string]*rate.Limiter{} // acota la memoria; como mucho regala unas pocas
		}
		own = rate.NewLimiter(rate.Every(askEvery), askBurst)
		a.perIP[ip] = own
	}
	a.mu.Unlock()
	if !own.Allow() {
		return false
	}
	if invited {
		return a.invited.Allow()
	}
	return a.all.Allow()
}

// ask anota que un desconocido quiso entrar.
func (d *door) ask(name, ip, via, host string) {
	if d.lists.Load().denied[pair{name, ip}] || !d.asks.allow(ip, inviteCode(host) != "") {
		return
	}
	ctx, cancel := context.WithTimeout(d.ctx, dbTimeout)
	defer cancel()
	now := time.Now()
	r := store.AccessRequest{ID: strings.ToLower(rand.Text()[:idLength]), Name: name, IP: ip, Via: via, FirstAt: now, LastAt: now}
	r.Invite, r.Invited = d.s.redeem(ctx, d.Instance, host, now)
	created, err := d.s.opts.Store.AddAccessRequest(ctx, d.Instance, r, store.AccessLimits{Pending: maxPending, PerIP: maxAsks, Refresh: retryRefresh})
	if err != nil {
		if d.ctx.Err() == nil {
			d.s.opts.Log.Error("guardar una solicitud de entrada", "instance", d.Instance, "error", err)
		}
		return
	}
	if created {
		d.s.announce(ctx, d.Instance, r)
	}
}

// pipe une al jugador con el servidor hasta que uno de los dos termina. first es lo que ya se leyó.
func (d *door) pipe(client, back net.Conn, from netip.AddrPort, first []byte) {
	if d.RealIP {
		header, err := mcwire.ProxyHeader(from, d.Backend)
		if err != nil {
			d.s.opts.Log.Error("pasar la dirección de un jugador", "instance", d.Instance, "error", err)
			return
		}
		first = append(header, first...)
	}
	if client.SetDeadline(time.Time{}) != nil {
		return
	}
	if _, err := back.Write(first); err != nil {
		return
	}
	done := make(chan struct{}, 2)
	go func() {
		_, _ = io.Copy(back, client)
		mcwire.CloseWrite(back)
		done <- struct{}{}
	}()
	go func() {
		_, _ = io.Copy(client, back)
		mcwire.CloseWrite(client) // deja llegar lo último que dijo el servidor, como el motivo de una expulsión
		done <- struct{}{}
	}()
	select {
	case <-done:
	case <-d.ctx.Done():
	}
	limit := time.Now().Add(mcwire.Farewell)
	_, _ = client.SetDeadline(limit), back.SetDeadline(limit)
	<-done
}

// asleep contesta por una instancia apagada, a quien llega por el túnel.
func (s *Service) asleep(conn net.Conn) {
	hello, err := s.hello(conn)
	if err != nil {
		return
	}
	if hello.Next == mcwire.Status {
		mcwire.AnswerStatus(conn, s.opts.Timeout, "Apagado", motdAsleep)
		return
	}
	if _, err := mcwire.Next(conn, maxPacket, s.opts.Timeout); err != nil {
		return
	}
	mcwire.Refuse(conn, motdAsleep)
	mcwire.Linger(conn)
}
